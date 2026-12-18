package smart

import (
	"strings"
	"testing"

	"smartdisk/internal/model"
)

func parse(t *testing.T, payload string) model.Disk {
	t.Helper()
	var d model.Disk
	d.PercentUsed, d.PercentLifeRemain = -1, -1
	if err := ParseSmartctl([]byte(payload), &d); err != nil {
		t.Fatalf("ParseSmartctl: %v", err)
	}
	return d
}

func TestParseSATAHDD(t *testing.T) {
	d := parse(t, sampleSATAHDD)
	if d.Model != "WDC WD40EFRX-68N32N0" {
		t.Errorf("model=%q", d.Model)
	}
	if d.Type != model.TypeHDD {
		t.Errorf("type=%v want HDD", d.Type)
	}
	if d.Capacity != 4000787030016 {
		t.Errorf("capacity=%d", d.Capacity)
	}
	if d.Temperature != 38 {
		t.Errorf("temp=%d", d.Temperature)
	}
	if d.PowerOnHours != 21340 {
		t.Errorf("poh=%d", d.PowerOnHours)
	}
	if len(d.Attrs) != 7 {
		t.Errorf("attrs=%d", len(d.Attrs))
	}
	if !d.SmartOK {
		t.Errorf("expected SmartOK")
	}
}

func TestParseSATASSDLife(t *testing.T) {
	d := parse(t, sampleSATASSD)
	if d.Type != model.TypeSSD {
		t.Errorf("type=%v want SSD", d.Type)
	}
	want := int64(42949672960) * 512
	if d.TotalBytesWritten != want {
		t.Errorf("tbw=%d want %d", d.TotalBytesWritten, want)
	}
	if d.WriteSource == "" {
		t.Error("SATA write source empty")
	}
	// Samsung 870 EVO uses vendor TBW estimate (attr241 written vs official TBW),
	// which is more authoritative than Wear_Leveling_Count. 20TB written of 600TB.
	if d.PercentUsed < 0 || d.PercentUsed > 10 {
		t.Errorf("percentUsed=%d want small (TBW estimate)", d.PercentUsed)
	}
	if d.PercentLifeRemain < 90 {
		t.Errorf("lifeRemain=%d want ~97 (TBW estimate)", d.PercentLifeRemain)
	}
	if d.LifeSource == "" {
		t.Errorf("expected LifeSource for TBW estimate")
	}
	if d.Vendor != "samsung" {
		t.Errorf("vendor=%q want samsung", d.Vendor)
	}
}

func TestParseNVMe(t *testing.T) {
	d := parse(t, sampleNVMe)
	if d.Type != model.TypeNVMe {
		t.Errorf("type=%v want NVMe", d.Type)
	}
	if d.PercentUsed != 7 {
		t.Errorf("percentUsed=%d", d.PercentUsed)
	}
	if d.PercentLifeRemain != 93 {
		t.Errorf("lifeRemain=%d", d.PercentLifeRemain)
	}
	if d.UnsafeShutdowns != 12 {
		t.Errorf("unsafe=%d", d.UnsafeShutdowns)
	}
	if d.Temperature != 45 {
		t.Errorf("temp=%d", d.Temperature)
	}
	want := int64(83886080) * 1000 * 512
	if d.TotalBytesWritten != want {
		t.Errorf("tbw=%d want %d", d.TotalBytesWritten, want)
	}
	if !strings.Contains(d.WriteSource, "NVMe") {
		t.Errorf("NVMe write source=%q", d.WriteSource)
	}
	// Full NVMe health log exposed for the SMART table.
	if d.NVMe == nil {
		t.Fatalf("expected NVMe health log")
	}
	if d.NVMe.AvailableSpare != 100 || d.NVMe.AvailableSpareThresh != 10 {
		t.Errorf("spare=%d/%d", d.NVMe.AvailableSpare, d.NVMe.AvailableSpareThresh)
	}
	if d.NVMe.MediaErrors != 0 || d.NVMe.NumErrLogEntries != 3 {
		t.Errorf("mediaErr=%d errLog=%d", d.NVMe.MediaErrors, d.NVMe.NumErrLogEntries)
	}
	if d.NVMe.DataUnitsWritten != 83886080 {
		t.Errorf("duw=%d", d.NVMe.DataUnitsWritten)
	}
}

func TestHealthGood(t *testing.T) {
	d := parse(t, sampleSATAHDD)
	Grade(&d)
	if d.Health != model.GradeGood {
		t.Errorf("health=%v want 优, notes=%v", d.Health, d.HealthNotes)
	}
}

func TestHealthCritical(t *testing.T) {
	d := parse(t, sampleFailingHDD)
	Grade(&d)
	if d.Health != model.GradeCritical {
		t.Errorf("health=%v want 危, notes=%v", d.Health, d.HealthNotes)
	}
	var reall, pend bool
	for _, a := range d.Attrs {
		if a.ID == 5 && a.Critical {
			reall = true
		}
		if a.ID == 197 && a.Critical {
			pend = true
		}
	}
	if !reall || !pend {
		t.Errorf("critical flags reall=%v pend=%v", reall, pend)
	}
}

func TestHealthUnknownWhenUnavailable(t *testing.T) {
	var d model.Disk
	d.SmartAvail = false
	Grade(&d)
	if d.Health != model.GradeUnknown {
		t.Errorf("health=%v want 未知", d.Health)
	}
}

func TestHealthDeferredExplainsAntiWakeReason(t *testing.T) {
	d := model.Disk{SmartAvail: false, SmartDeferred: true}
	Grade(&d)
	if len(d.HealthNotes) != 1 || !strings.Contains(d.HealthNotes[0], "避免唤醒") {
		t.Fatalf("deferred health note=%v", d.HealthNotes)
	}
	if strings.Contains(d.HealthNotes[0], "USB") {
		t.Fatalf("deferred health note wrongly blames USB: %v", d.HealthNotes)
	}
}

func TestPHYEventSpecificNames(t *testing.T) {
	cases := map[string]string{
		"Command iCRC errors": "命令 CRC 错误",
		"Data iCRC errors":    "数据 CRC 错误",
		"Other iCRC errors":   "接口 CRC 错误",
	}
	for in, want := range cases {
		if got := phyEventCn(in); got != want {
			t.Errorf("phyEventCn(%q)=%q want %q", in, got, want)
		}
	}
}

func TestBridgeDB(t *testing.T) {
	lsusb := ParseLsusb("Bus 002 Device 003: ID 174c:55aa ASMedia Technology Inc. ASM1051E")
	b := BridgeFor("174c", "55aa", lsusb)
	if b == nil || b.Passthrough != "sat" {
		t.Errorf("bridge=%+v", b)
	}
	b2 := BridgeFor("152d", "0578", lsusb)
	if b2 == nil || b2.Chip == "" || b2.Passthrough == "" {
		t.Errorf("jmicron=%+v", b2)
	}
	b3 := BridgeFor("aaaa", "bbbb", lsusb)
	if b3 == nil || b3.Chip == "" {
		t.Errorf("unknown=%+v", b3)
	}
	ord := PassthroughOrder(b2)
	if len(ord) == 0 || ord[0] != b2.Passthrough {
		t.Errorf("order=%v", ord)
	}
}

func TestParseGbps(t *testing.T) {
	cases := map[string]float64{
		"6.0 Gb/s": 6.0,
		"3.0 Gb/s": 3.0,
		"1.5 Gb/s": 1.5,
		"16.0GT/s": 0, // no space; handled by leadingFloat in collector
		"":         0,
		"unknown":  0,
	}
	for in, want := range cases {
		if got := parseGbps(in); got != want {
			t.Errorf("parseGbps(%q)=%v want %v", in, got, want)
		}
	}
}

// Regression: identical current/max speed strings must NOT be flagged as
// downgraded even if the underlying enum values differ.
func TestLinkNotDowngradedWhenEqual(t *testing.T) {
	payload := `{
	  "device": {"name":"/dev/sdx","info_name":"/dev/sdx","type":"scsi","protocol":"SCSI"},
	  "model_name":"Test HDD","serial_number":"ABC","user_capacity":{"bytes":1000000000},
	  "rotation_rate":7200,
	  "interface_speed": {
	    "max": {"sata_value": 14, "string": "6.0 Gb/s", "units": "Gb/s"},
	    "current": {"sata_value": 13, "string": "6.0 Gb/s", "units": "Gb/s"}
	  },
	  "smart_support": {"available": true, "enabled": true},
	  "smart_status": {"passed": true}
	}`
	var d model.Disk
	d.PercentUsed, d.PercentLifeRemain = -1, -1
	if err := ParseSmartctl([]byte(payload), &d); err != nil {
		t.Fatal(err)
	}
	if d.Link == nil {
		t.Fatal("expected link")
	}
	if d.Link.Downgraded {
		t.Errorf("6.0/6.0 should NOT be downgraded, got downgraded=true")
	}
}

func TestLinkDowngradedWhenLower(t *testing.T) {
	payload := `{
	  "device": {"name":"/dev/sdy","info_name":"/dev/sdy","type":"scsi","protocol":"SCSI"},
	  "model_name":"Test SSD","serial_number":"DEF","user_capacity":{"bytes":1000000000},
	  "rotation_rate":0,
	  "interface_speed": {
	    "max": {"sata_value": 14, "string": "6.0 Gb/s", "units": "Gb/s"},
	    "current": {"sata_value": 7, "string": "3.0 Gb/s", "units": "Gb/s"}
	  },
	  "smart_support": {"available": true, "enabled": true},
	  "smart_status": {"passed": true}
	}`
	var d model.Disk
	d.PercentUsed, d.PercentLifeRemain = -1, -1
	if err := ParseSmartctl([]byte(payload), &d); err != nil {
		t.Fatal(err)
	}
	if !d.Link.Downgraded {
		t.Errorf("3.0/6.0 SHOULD be downgraded, got false")
	}
}

// rotation_rate == 0 is unreliable (some HDDs / USB bridges report 0). When
// lsblk already told us the device is rotational (d.Rotational=true), SMART
// must NOT downgrade it to SSD. Regression for ST500DM002-style HDDs.
func TestRotationalPreservedWhenSmartReportsZeroRPM(t *testing.T) {
	d := &model.Disk{Rotational: true, Type: model.TypeHDD}
	if err := ParseSmartctl([]byte(sampleSATASSD), d); err != nil {
		t.Fatalf("parse: %v", err)
	}
	if d.Type != model.TypeHDD || !d.Rotational {
		t.Errorf("lsblk-rotational disk downgraded by SMART rotation_rate=0: type=%v rot=%v", d.Type, d.Rotational)
	}
}

func TestParseRealSmartctl7NVMeIntegerCapacityAndHealth(t *testing.T) {
	payload := `{
	  "device": {"name": "/dev/nvme0n1", "type": "nvme", "protocol": "NVMe"},
	  "model_name": "WD_BLACK SN850X 2000GB",
	  "serial_number": "WDS-REAL-1",
	  "nvme_total_capacity": 2000398934016,
	  "smart_status": {"passed": true},
	  "nvme_smart_health_information_log": {
	    "critical_warning": 2,
	    "temperature": 42,
	    "available_spare": 5,
	    "available_spare_threshold": 10,
	    "percentage_used": 10,
	    "data_units_written": 1000,
	    "power_on_hours": 100,
	    "power_cycles": 20,
	    "media_errors": 3
	  }
	}`
	d := parse(t, payload)
	if d.Capacity != 2000398934016 {
		t.Fatalf("nvme integer capacity=%d want 2000398934016", d.Capacity)
	}
	Grade(&d)
	if d.Health != model.GradeCritical {
		t.Fatalf("nvme with critical_warning+media_errors+low_spare health=%v want 危; notes=%v", d.Health, d.HealthNotes)
	}
	joined := strings.Join(d.HealthNotes, " | ")
	for _, want := range []string{"严重警告", "介质", "备用空间"} {
		if !strings.Contains(joined, want) {
			t.Errorf("missing %q in NVMe health notes: %s", want, joined)
		}
	}
}

func TestParseRealSmartctl7ATASchema(t *testing.T) {
	payload := `{
	  "device": {"name": "/dev/sda", "type": "sat", "protocol": "ATA"},
	  "model_name": "WDC WD40EFRX",
	  "serial_number": "WD-REAL-7X",
	  "rotation_rate": 5400,
	  "ata_apm": {"enabled": true, "level": 128},
	  "smart_support": {"available": true, "enabled": true},
	  "smart_status": {"passed": true},
	  "temperature": {"current": 36, "lifetime_min": 19, "lifetime_max": 48},
	  "sata_phy_event_counters": {"table": [
	    {"id": 1, "name": "Command failed due to ICRC error", "value": 2}
	  ]},
	  "ata_smart_self_test_log": {
	    "standard": {
	      "revision": 1,
	      "table": [
	        {"type": {"value": 1, "string": "Short offline"}, "status": {"value": 0, "string": "Completed without error", "passed": true}, "lifetime_hours": 500}
	      ]
	    }
	  },
	  "ata_smart_error_log": {
	    "summary": {
	      "revision": 1,
	      "table": [
	        {"error_number": 1, "lifetime_hours": 450, "error_description": "UNC error"}
	      ]
	    }
	  },
	  "ata_device_statistics": {
	    "pages": [
	      {
	        "number": 1,
	        "name": "General Statistics",
	        "table": [
	          {"offset": 8, "name": "Power-on Hours", "value": 600, "flags": {"value": 192, "string": "V--- ", "valid": true, "monitored_condition_met": false}},
	          {"offset": 16, "name": "Number of Grown Defective Blocks", "value": 1, "flags": {"value": 200, "string": "V-M- ", "valid": true, "monitored_condition_met": true}}
	        ]
	      }
	    ]
	  },
	  "ata_smart_attributes": {"table": []}
	}`
	d := parse(t, payload)
	if d.APMLevel != 128 {
		t.Errorf("ata_apm level=%d want 128", d.APMLevel)
	}
	if len(d.SelfTests) != 1 || !d.SelfTests[0].Passed {
		t.Errorf("standard self-test log not parsed: %+v", d.SelfTests)
	}
	if len(d.ATAErrorLog) != 1 || d.ATAErrorLog[0].Description != "UNC error" {
		t.Errorf("summary error log not parsed: %+v", d.ATAErrorLog)
	}
	if len(d.DevStats) != 2 || d.DevStats[0].Flagged || !d.DevStats[1].Flagged {
		t.Errorf("device statistics flags object not parsed: %+v", d.DevStats)
	}
	if d.TempHistory == nil || d.TempHistory.Min != 19 || d.TempHistory.Max != 48 {
		t.Errorf("temperature lifetime min/max not parsed: %+v", d.TempHistory)
	}
	if len(d.SATAPhy) != 1 || d.SATAPhy[0].Value != 2 {
		t.Errorf("sata_phy_event_counters not parsed: %+v", d.SATAPhy)
	}
}

func TestBridgePassthroughTokensAreValidSingleValues(t *testing.T) {
	b := BridgeFor("152d", "0578", nil)
	if strings.Contains(b.Passthrough, ",") {
		t.Fatalf("invalid comma-joined passthrough: %q", b.Passthrough)
	}
	ord := PassthroughOrder(b)
	if len(ord) < 2 || ord[0] != "sat" || ord[1] != "usbjmicron" {
		t.Fatalf("JMS578 order=%v want [sat usbjmicron ...]", ord)
	}
	for _, p := range ord {
		if strings.Contains(p, ",") {
			t.Fatalf("invalid passthrough entry %q in %v", p, ord)
		}
	}
	asm := BridgeFor("174c", "2364", nil)
	if asm.Passthrough != "sntasmedia" {
		t.Fatalf("ASM2364 passthrough=%q want sntasmedia", asm.Passthrough)
	}
}

func TestDeriveATALifeCrucial202Samsung177AndAttr231(t *testing.T) {
	// Crucial MX500: ID 202 Percent_Lifetime_Remain has Value=99 (remaining), Raw=1 (used).
	crucial := []model.SmartAttr{
		{ID: 202, Name: "Percent_Lifetime_Remain", Value: 99, RawValue: 1},
	}
	used, rem, _, _ := deriveATALife(crucial, VendorMicron)
	if rem != 99 || used != 1 {
		t.Fatalf("Crucial attr202: rem=%d used=%d want 99/1", rem, used)
	}

	// Non-table Samsung SSD: ID 177 Wear_Leveling_Count has Value=95 (remaining), Raw=180 (P/E cycles).
	samsung := []model.SmartAttr{
		{ID: 177, Name: "Wear_Leveling_Count", Value: 95, RawValue: 180},
	}
	used, rem, _, _ = deriveATALife(samsung, VendorSamsung)
	if rem != 95 || used != 5 {
		t.Fatalf("Samsung attr177: rem=%d used=%d want 95/5", rem, used)
	}

	// Intel/Kingston attr231 SSD_Life_Left with normalized Value=96 and Raw=0.
	d := &model.Disk{Model: "INTEL SSDSC2KB480G8"}
	attrs := []model.SmartAttr{{ID: 231, Name: "SSD_Life_Left", Value: 96, RawValue: 0}}
	vrem, _, ok := deriveVendorLife(d, VendorIntel, attrs, 512)
	if !ok || vrem != 96 {
		t.Fatalf("attr231 normalized: ok=%v rem=%d want true/96", ok, vrem)
	}

	// Unrelated model containing S100 must NOT be misclassified as Phison.
	if v := vendorOf("HGST HUS724040ALS100"); v == VendorPhison {
		t.Fatalf("HGST HUS724040ALS100 wrongly matched VendorPhison")
	}
}

func TestHealthChecksNVMeFailWithoutSmartSupportAndWhenFailed(t *testing.T) {
	d := model.Disk{
		Type:           model.TypeNVMe,
		SmartAvail:     true,
		SmartSupported: false,
		SmartOK:        false,
		NVMe:           &model.NVMeHealth{AvailableSpare: 100, AvailableSpareThresh: 10},
	}
	Grade(&d)
	if d.Health != model.GradeCritical {
		t.Fatalf("NVMe failing without smart_support got %v want 危", d.Health)
	}

	d2 := model.Disk{
		Type:           model.TypeHDD,
		SmartAvail:     true,
		SmartSupported: true,
		SmartEnabled:   true,
		SmartOK:        true,
		Attrs:          []model.SmartAttr{{ID: 3, Name: "Spin_Up_Time", Cn: "主轴启动时间", WhenFailed: "FAILING_NOW"}},
	}
	Grade(&d2)
	if d2.Health != model.GradeCritical || !d2.Attrs[0].Critical {
		t.Fatalf("FAILING_NOW attr not graded critical: health=%v attr=%+v", d2.Health, d2.Attrs[0])
	}
}
