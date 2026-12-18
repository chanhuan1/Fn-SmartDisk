package collector

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"smartdisk/internal/model"
)

type failCommandRunner struct {
	inner  Runner
	prefix string
	err    error
}

func (r *failCommandRunner) Run(ctx context.Context, argv ...string) (string, string, error) {
	if strings.HasPrefix(strings.Join(argv, " "), r.prefix) {
		return "", "injected failure", r.err
	}
	return r.inner.Run(ctx, argv...)
}

func TestSMARTZeroRPMDoesNotDowngradeRotationalHDD(t *testing.T) {
	resp := baseResp(sataHDDLsblk, "ACTIVE")
	resp["smartctl -a -j -d sat /dev/sda"] = `{"device":{"name":"/dev/sda"},"model_name":"USB HDD",
	"serial_number":"WD-WX11","rotation_rate":0,"smart_support":{"available":true,"enabled":true},
	"smart_status":{"passed":true},"ata_smart_attributes":{"revision":16,"table":[]}}`
	c, _ := newTestCollector(t, resp)
	disks, err := c.Refresh(context.Background())
	if err != nil {
		t.Fatalf("Refresh: %v", err)
	}
	if len(disks) != 1 {
		t.Fatalf("disks=%d want 1", len(disks))
	}
	d := disks[0]
	if !d.Rotational || d.Type != model.TypeHDD || !d.CanOffline {
		t.Fatalf("zero-RPM SMART downgraded HDD: rotational=%v type=%v canOffline=%v", d.Rotational, d.Type, d.CanOffline)
	}
}

func TestWholeDiskFilesystemIncludedAndUnmounted(t *testing.T) {
	const lsblk = `{"blockdevices":[{"name":"sda","path":"/dev/sda","type":"disk","tran":"sata",
	"size":"1000000000000","model":"WDC WD10","serial":"WD-WX10","rota":true,
	"fstype":"ext4","uuid":"whole-uuid","mountpoint":"/vol10","mountpoints":["/vol10"]}]}`
	resp := baseResp(lsblk, "ACTIVE")
	c, r := newTestCollector(t, resp)
	disks, err := c.Refresh(context.Background())
	if err != nil {
		t.Fatalf("Refresh: %v", err)
	}
	if len(disks) != 1 || len(disks[0].VolumePaths) != 1 || disks[0].VolumePaths[0] != "/vol10" {
		t.Fatalf("whole-disk mount missing from volume paths: %+v", disks)
	}
	if len(disks[0].Chain) != 1 || disks[0].Chain[0].Depth != 1 || disks[0].Chain[0].MountPoint != "/vol10" {
		t.Fatalf("whole-disk mount missing from chain: %+v", disks[0].Chain)
	}
	if _, err := c.Offline(context.Background(), "sda", false, false); err != nil {
		t.Fatalf("Offline: %v", err)
	}
	found := false
	for _, call := range r.calls {
		if call == "umount -l /vol10" {
			found = true
		}
	}
	if !found {
		t.Fatalf("whole-disk filesystem was not unmounted: %v", r.calls)
	}
}

func TestOfflineSyncFailureAbortsAndClearsPending(t *testing.T) {
	c, r := newTestCollector(t, baseResp(sataHDDLsblk, "ACTIVE"))
	fail := &failCommandRunner{inner: r, prefix: "sync", err: errors.New("sync failed")}
	c.run = fail
	if _, err := c.Offline(context.Background(), "sda", false, false); err == nil {
		t.Fatal("Offline must fail when sync fails")
	}
	for _, call := range r.calls {
		if strings.HasPrefix(call, "umount") || strings.HasPrefix(call, "sh -c echo offline") {
			t.Fatalf("destructive command ran after sync failure: %q", call)
		}
	}
	rec := c.hibernate.get("sn:WD-WX11")
	if rec == nil || rec.PendingOffline || rec.Offline {
		t.Fatalf("pending state not cleared after sync failure: %+v", rec)
	}
}

func TestOfflinePersistenceFailureAbortsBeforeHardwareMutation(t *testing.T) {
	c, r := newTestCollector(t, baseResp(sataHDDLsblk, "ACTIVE"))
	blocker := filepath.Join(t.TempDir(), "not-a-directory")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	c.hibernate.path = filepath.Join(blocker, "hibernate.json")
	if _, err := c.Offline(context.Background(), "sda", false, false); err == nil {
		t.Fatal("Offline must fail when recovery state cannot be persisted")
	}
	for _, call := range r.calls {
		if strings.HasPrefix(call, "sync") || strings.HasPrefix(call, "umount") || strings.HasPrefix(call, "sh -c echo offline") {
			t.Fatalf("hardware mutation ran without durable recovery state: %q", call)
		}
	}
}

func TestOfflineRollbackUsesUUID(t *testing.T) {
	c, r := newTestCollector(t, baseResp(sataHDDLsblk, "ACTIVE"))
	fail := &failCommandRunner{inner: r, prefix: "sh -c echo offline", err: errors.New("sysfs failed")}
	c.run = fail
	if _, err := c.Offline(context.Background(), "sda", false, false); err == nil {
		t.Fatal("Offline must fail when sysfs write fails")
	}
	found := false
	for _, call := range r.calls {
		if call == "mount UUID=uu-11 /vol9" {
			found = true
		}
	}
	if !found {
		t.Fatalf("rollback did not use UUID mount: %v", r.calls)
	}
	rec := c.hibernate.get("sn:WD-WX11")
	if rec == nil || rec.PendingOffline || rec.Offline {
		t.Fatalf("failed offline left pending state: %+v", rec)
	}
}

func TestWakeWarnsWhenAnyOriginalVolumeMissing(t *testing.T) {
	resp := baseResp(mixedHDDLsblk, "ACTIVE")
	resp["smartctl -a -j -d sat /dev/sdd"] = `{"device":{"name":"/dev/sdd"},"model_name":"WDC WD40",
	"serial_number":"WD-WX33","rotation_rate":5400,"smart_support":{"available":true,"enabled":true},
	"smart_status":{"passed":true},"ata_smart_attributes":{"revision":16,"table":[]}}`
	c, _ := newTestCollector(t, resp)
	disks, err := c.List(context.Background())
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	var depths []int
	for _, hop := range disks[0].Chain {
		depths = append(depths, hop.Depth)
	}
	if len(depths) != 3 || depths[0] != 1 || depths[1] != 2 || depths[2] != 1 {
		t.Fatalf("branch depths=%v want [1 2 1]", depths)
	}
	if _, err := c.Offline(context.Background(), "sdd", true, true); err != nil {
		t.Fatalf("Offline: %v", err)
	}
	oldStat := statDevice
	statDevice = func(string) (os.FileInfo, error) { return nil, nil }
	defer func() { statDevice = oldStat }()
	const directOnly = `{"blockdevices":[{"name":"sdd","path":"/dev/sdd","type":"disk","tran":"sata",
	"size":"2000398934016","model":"WDC WD40","serial":"WD-WX33","rota":true,
	"children":[{"name":"sdd2","path":"/dev/sdd2","type":"part","size":"1000198840320",
	"fstype":"ext4","uuid":"ext4-uu","mountpoint":"/vol8","mountpoints":["/vol8"]}]}]}`
	c.run = &scriptRunner{resp: baseResp(directOnly, "ACTIVE")}
	res, err := c.Wake(context.Background(), "sdd")
	if err != nil {
		t.Fatalf("Wake: %v", err)
	}
	if !strings.Contains(res.Message, "/vol3") || !strings.Contains(res.Message, "暂未回挂") {
		t.Fatalf("missing RAID volume not reported: %s", res.Message)
	}
	evts := c.PowerEvents(10)
	var wake *model.PowerEvent
	for i := range evts {
		if evts[i].Action == "wake" {
			wake = &evts[i]
			break
		}
	}
	if wake == nil || !wake.OK || !wake.Warn || !res.Warn {
		t.Fatalf("degraded wake must be ok+warn (提示), not a failure: evt=%+v res=%+v", wake, res)
	}
}

func TestPendingOfflineIsReconciledAndCleared(t *testing.T) {
	dir := t.TempDir()
	storePath := filepath.Join(dir, "hibernate.json")
	records := []*HibernateRecord{{
		ID: "sda", Name: "/dev/sda", Model: "WDC WD40", Serial: "WD-WX11",
		PendingOffline: true, OfflineAt: 0,
		VolumePaths: []string{"/vol9"},
		Mounts:      []MountRef{{UUID: "uu-11", MountPoint: "/vol9"}},
	}}
	b, _ := json.Marshal(records)
	if err := os.WriteFile(storePath, b, 0o600); err != nil {
		t.Fatal(err)
	}
	c, r := newTestCollector(t, baseResp(sataHDDLsblk, "ACTIVE"))
	c.hibernate = loadHibernateStore(storePath)
	if _, err := c.Refresh(context.Background()); err != nil {
		t.Fatalf("Refresh: %v", err)
	}
	found := false
	for _, call := range r.calls {
		if call == "mount UUID=uu-11 /vol9" {
			found = true
		}
	}
	if !found {
		t.Fatalf("pending offline mounts were not restored: %v", r.calls)
	}
	rec := c.hibernate.get("sn:WD-WX11")
	if rec == nil || rec.PendingOffline || rec.Offline {
		t.Fatalf("pending state not reconciled: %+v", rec)
	}
}

func TestBtrfsUsesDeviceForMatchingMount(t *testing.T) {
	d := &model.Disk{ID: "sdd", Chain: []model.ChainHop{
		{Name: "sdd1", MountPoint: "/vol3", Depth: 1},
		{Name: "md0", MountPoint: "/vol3", Depth: 2},
		{Name: "sdd2", MountPoint: "/vol8", Depth: 1},
	}}
	if got := chainDeviceForMount(d, "/vol3"); got != "/dev/md0" {
		t.Fatalf("chainDeviceForMount(/vol3)=%q want /dev/md0", got)
	}
	if got := chainDeviceForMount(d, "/vol8"); got != "/dev/sdd2" {
		t.Fatalf("chainDeviceForMount(/vol8)=%q want /dev/sdd2", got)
	}
}

func TestNotePersistenceFailureIsReturned(t *testing.T) {
	c, _ := newTestCollector(t, baseResp(sataHDDLsblk, "ACTIVE"))
	if _, err := c.List(context.Background()); err != nil {
		t.Fatalf("List: %v", err)
	}
	blocker := filepath.Join(t.TempDir(), "not-a-directory")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	c.hibernate.path = filepath.Join(blocker, "hibernate.json")
	if _, err := c.SetNote(context.Background(), "sda", "冷备盘"); err == nil {
		t.Fatal("SetNote must report persistence failure")
	}
	if rec := c.hibernate.get("sn:WD-WX11"); rec == nil || rec.Note != "" {
		t.Fatalf("failed note write mutated memory: %+v", rec)
	}
}

func TestWakeRemountFailurePreservesMountsAndCacheWakeButton(t *testing.T) {
	c, _ := newTestCollector(t, baseResp(sataHDDLsblk, "ACTIVE"))
	if _, err := c.List(context.Background()); err != nil {
		t.Fatalf("List: %v", err)
	}
	if _, err := c.Offline(context.Background(), "sda", false, false); err != nil {
		t.Fatalf("Offline: %v", err)
	}
	oldStat := statDevice
	statDevice = func(string) (os.FileInfo, error) { return nil, nil }
	defer func() { statDevice = oldStat }()

	// Simulate real failed remount: mount errors AND lsblk shows no mountpoint.
	unmounted := `{"blockdevices":[{"name":"sda","path":"/dev/sda","type":"disk","tran":"sata",
	"size":"2000398934016","model":"WDC WD40","serial":"WD-WX11","rota":true,
	"children":[{"name":"sda1","path":"/dev/sda1","type":"part","size":"2000396746752",
	"fstype":"ext4","uuid":"uu-11"}]}]}`
	resp := baseResp(unmounted, "ACTIVE")
	delete(resp, "mount")
	c.run = &scriptRunner{resp: resp}

	res, err := c.Wake(context.Background(), "sda")
	if err != nil {
		t.Fatalf("Wake: %v", err)
	}
	if res.Disk == nil || !res.Disk.Hibernated || !res.Disk.CanWake {
		t.Fatalf("Wake result lost Hibernated/CanWake on remount failure: %+v", res.Disk)
	}
	// Recovery mounts in hibernate.json must NOT be wiped by refreshSingleDiskLocked.
	rec := c.hibernate.get("sn:WD-WX11")
	if rec == nil || !rec.Offline || len(rec.Mounts) != 1 || rec.Mounts[0].MountPoint != "/vol9" {
		t.Fatalf("hibernate recovery mounts wiped on failed remount: %+v", rec)
	}
	// Cached overview must still expose CanWake + OfflineAt so the UI offers retry.
	disks, err := c.List(context.Background())
	if err != nil || len(disks) != 1 || !disks[0].CanWake || disks[0].ToSummary().OfflineAt == 0 {
		t.Fatalf("cached disk lost CanWake or OfflineAt: %+v err=%v", disks, err)
	}
}

func TestRefreshDiskOnKernelOfflineDiskPreservesRecoveryMounts(t *testing.T) {
	resp := baseResp(sataHDDLsblk, "ACTIVE")
	c, _ := newTestCollector(t, resp)
	if _, err := c.Offline(context.Background(), "sda", false, false); err != nil {
		t.Fatalf("Offline: %v", err)
	}
	unmounted := `{"blockdevices":[{"name":"sda","path":"/dev/sda","type":"disk","tran":"sata",
	"size":"2000398934016","model":"WDC WD40","serial":"WD-WX11","rota":true}]}`
	resp2 := baseResp(unmounted, "ACTIVE")
	resp2["cat /sys/block/sda/device/state"] = "offline\n"
	c.run = &scriptRunner{resp: resp2}

	d, err := c.RefreshDisk(context.Background(), "sda")
	if err != nil {
		t.Fatalf("RefreshDisk: %v", err)
	}
	if !d.Hibernated || !d.CanWake || d.PowerState != "offline" {
		t.Fatalf("RefreshDisk cleared offline state: %+v", d)
	}
	rec := c.hibernate.get("sn:WD-WX11")
	if rec == nil || !rec.Offline || len(rec.Mounts) != 1 || rec.Mounts[0].MountPoint != "/vol9" {
		t.Fatalf("RefreshDisk wiped offline recovery mounts: %+v", rec)
	}
}

func TestOfflineAbortsAndRollsBackWhenHdparmFails(t *testing.T) {
	c, r := newTestCollector(t, baseResp(sataHDDLsblk, "ACTIVE"))
	c.run = &failCommandRunner{inner: r, prefix: "hdparm -y", err: errors.New("hdparm missing")}
	if _, err := c.Offline(context.Background(), "sda", false, false); err == nil {
		t.Fatal("Offline must fail when hdparm -y fails")
	}
	for _, call := range r.calls {
		if strings.HasPrefix(call, "sh -c echo offline") {
			t.Fatalf("isolated spinning disk after hdparm failure: %q", call)
		}
	}
	rolledBack := false
	for _, call := range r.calls {
		if call == "mount UUID=uu-11 /vol9" {
			rolledBack = true
		}
	}
	if !rolledBack {
		t.Fatalf("did not roll back mount after hdparm failure: %v", r.calls)
	}
}

func TestMultiBranchUnderRaidDoesNotLeakToNonRaidLVM(t *testing.T) {
	store := loadHibernateStore("")
	d := &model.Disk{
		ID: "sdd", Serial: "SER-MULTI",
		Chain: []model.ChainHop{
			{Name: "sdd1", Depth: 1, IsRaid: true, UUID: "raid-uu"},
			{Name: "md0", Depth: 2, IsRaid: true, UUID: "btrfs-uu", MountPoint: "/vol3"},
			{Name: "sdd2", Depth: 1, IsRaid: false, UUID: "pv-uu"},
			{Name: "vg-lv", Depth: 2, IsRaid: false, UUID: "lv-uu", MountPoint: "/vol8"},
		},
	}
	if err := store.upsertFromDisk(d); err != nil {
		t.Fatal(err)
	}
	rec := store.get("sn:SER-MULTI")
	if rec == nil || len(rec.Mounts) != 2 {
		t.Fatalf("bad mounts: %+v", rec)
	}
	for _, m := range rec.Mounts {
		if m.MountPoint == "/vol3" && !m.Noauto {
			t.Errorf("/vol3 should be Noauto")
		}
		if m.MountPoint == "/vol8" && m.Noauto {
			t.Errorf("non-RAID LVM branch /vol8 wrongly leaked Noauto=true")
		}
	}
}

func TestSetNotePreservesSerialIdentityAndBtrfsUsesDevicePath(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "hibernate.json")
	s := loadHibernateStore(p)
	d := &model.Disk{ID: "sda", Name: "/dev/sda", Serial: "SN-NOTE-1", Model: "WDC"}
	if err := s.setNote(d, "冷备盘"); err != nil {
		t.Fatal(err)
	}
	// Reload from disk and verify it is still indexed by serial after reboot.
	s2 := loadHibernateStore(p)
	relettered := &model.Disk{ID: "sdd", Name: "/dev/sdd", Serial: "SN-NOTE-1"}
	if got := s2.noteFor(relettered); got != "冷备盘" {
		t.Fatalf("note lost after reload+reletter: got %q", got)
	}

	// btrfs multi-device pool matching /dev/mapper/trim_vol-0 via DevicePath.
	disk := &model.Disk{
		ID:          "sda",
		VolumePaths: []string{"/vol2"},
		Chain: []model.ChainHop{
			{Name: "trim_vol-0", DevicePath: "/dev/mapper/trim_vol-0", FsType: "btrfs", MountPoint: "/vol2", Depth: 3},
		},
	}
	if got := chainDeviceForMount(disk, "/vol2"); got != "/dev/mapper/trim_vol-0" {
		t.Fatalf("chainDeviceForMount=%q want /dev/mapper/trim_vol-0", got)
	}
}

func TestParsePowerStateHandlesRealSmartctlJSON(t *testing.T) {
	cases := []struct {
		name string
		out  string
		want string
	}{
		{"json73_active", `{"smartctl":{"exit_status":0},"power_mode":"ACTIVE or IDLE"}`, "active"},
		{"json73_standby", `{"smartctl":{"exit_status":2},"power_mode":"STANDBY"}`, "standby"},
		{"json73_sleep", `{"smartctl":{"exit_status":2,"messages":[{"string":"Device is in SLEEP mode, exit(2)"}]}}`, "standby"},
		{"json70_awake_no_power_mode", `{"smartctl":{"exit_status":0},"model_name":"WDC WD40"}`, "active"},
		{"json_not_implemented", `{"smartctl":{"exit_status":0,"messages":[{"string":"CHECK POWER MODE not implemented, ignoring -n option"}]},"model_name":"USB"}`, ""},
		{"text_model_name_false_positive", "Device Model: WD Active Idle 4TB\n", ""},
		{"text_standby_line", "Device is in STANDBY mode, exit(2)\n", "standby"},
	}
	for _, tc := range cases {
		if got := parsePowerState(tc.out); got != tc.want {
			t.Errorf("%s: parsePowerState=%q want %q", tc.name, got, tc.want)
		}
	}
}

func TestRaidUsageDeduplicatedAndClamped(t *testing.T) {
	// Two 4TB disks sharing one 8TB RAID0/5 filesystem with 6TB used.
	const raidTwo = `{"blockdevices":[
	  {"name":"sda","path":"/dev/sda","type":"disk","tran":"sata","size":"4000000000000","model":"WD4","serial":"S1","rota":true,
	   "children":[{"name":"md0","path":"/dev/md0","type":"raid0","fstype":"btrfs","uuid":"pool-1","mountpoint":"/vol2","fsused":"6000000000000","fssize":"8000000000000"}]},
	  {"name":"sdb","path":"/dev/sdb","type":"disk","tran":"sata","size":"4000000000000","model":"WD4","serial":"S2","rota":true,
	   "children":[{"name":"md0","path":"/dev/md0","type":"raid0","fstype":"btrfs","uuid":"pool-1","mountpoint":"/vol2","fsused":"6000000000000","fssize":"8000000000000"}]}
	]}`
	c, _ := newTestCollector(t, baseResp(raidTwo, "ACTIVE"))
	disks, err := c.List(context.Background())
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	for _, d := range disks {
		if d.UsagePercent > 100 || d.UsagePercent != 75 {
			t.Fatalf("disk %s usagePercent=%d want 75 (clamped against fssize)", d.ID, d.UsagePercent)
		}
	}
	if got := model.DedupedTotalUsed(disks); got != 6000000000000 {
		t.Fatalf("DedupedTotalUsed=%d want 6000000000000 (not double-counted)", got)
	}
}
