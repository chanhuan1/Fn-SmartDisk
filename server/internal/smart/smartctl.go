// Package smart parses smartctl JSON output (-a -j) into the canonical model.
// It tolerates partial / vendor-specific payloads and never fails hard on a
// missing field; unknown values are represented with the model's sentinels.
package smart

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"smartdisk/internal/model"
)

// smartctlJSON mirrors the subset of smartctl -a -j we consume. Fields are
// pointers or zero-tolerant so partial payloads still parse.
type smartctlJSON struct {
	Device struct {
		Name     string `json:"name"`
		InfoName string `json:"info_name"`
		Type     string `json:"type"`
		Protocol string `json:"protocol"`
	} `json:"device"`
	ModelName    string `json:"model_name"`
	ModelFamily  string `json:"model_family"`
	SerialNumber string `json:"serial_number"`
	Firmware     string `json:"firmware_version"`
	WWN          *struct {
		NAA int   `json:"naa"`
		OUI int   `json:"oui"`
		ID  int64 `json:"id"`
	} `json:"wwn"`
	EUI64 *struct {
		OUI int   `json:"oui"`
		ID  int64 `json:"id"`
	} `json:"eui64"`
	NGUID string `json:"nguid"`
	// Drive write cache / NCQ / APM (from smartctl -x/-g JSON where available).
	WriteCache *struct {
		Size int64 `json:"size"`
	} `json:"write_cache"`
	NCQDepth int `json:"ncq_depth"`
	APMLevel int `json:"apm_level"`
	ATAApm   *struct {
		Enabled bool `json:"enabled"`
		Level   int  `json:"level"`
	} `json:"ata_apm"`
	UserCapacity struct {
		Blocks int64 `json:"blocks"`
		Bytes  int64 `json:"bytes"`
	} `json:"user_capacity"`
	NVMeCapacity flexBytes `json:"nvme_total_capacity"`
	RotationRate int       `json:"rotation_rate"` // 0 => SSD
	SmartSupport struct {
		Available bool `json:"available"`
		Enabled   bool `json:"enabled"`
	} `json:"smart_support"`
	SmartStatus *struct {
		Passed bool `json:"passed"`
	} `json:"smart_status"`
	Temperature struct {
		Current     int  `json:"current"`
		OpLimitMin  *int `json:"op_limit_min"`
		OpLimitMax  *int `json:"op_limit_max"`
		LifetimeMin *int `json:"lifetime_min"`
		LifetimeMax *int `json:"lifetime_max"`
	} `json:"temperature"`
	PowerOnTime struct {
		Hours int64 `json:"hours"`
	} `json:"power_on_time"`
	PowerCycleCount int64 `json:"power_cycle_count"`

	ATASmartAttributes *struct {
		Table []struct {
			ID         int    `json:"id"`
			Name       string `json:"name"`
			Value      int    `json:"value"`
			Worst      int    `json:"worst"`
			Thresh     int    `json:"thresh"`
			WhenFailed string `json:"when_failed"`
			Raw        struct {
				Value  int64  `json:"value"`
				String string `json:"string"`
			} `json:"raw"`
		} `json:"table"`
	} `json:"ata_smart_attributes"`

	NVMeSmartHealthLog *struct {
		Temperature          int   `json:"temperature"`
		AvailableSpare       int   `json:"available_spare"`
		AvailableSpareThresh int   `json:"available_spare_threshold"`
		PercentageUsed       int   `json:"percentage_used"`
		DataUnitsRead        int64 `json:"data_units_read"`
		DataUnitsWritten     int64 `json:"data_units_written"`
		HostReadCommands     int64 `json:"host_read_commands"`
		HostWriteCommands    int64 `json:"host_write_commands"`
		ControllerBusyTime   int64 `json:"controller_busy_time"`
		PowerOnHours         int64 `json:"power_on_hours"`
		PowerCycles          int64 `json:"power_cycles"`
		UnsafeShutdowns      int64 `json:"unsafe_shutdowns"`
		MediaErrors          int64 `json:"media_errors"`
		NumErrLogEntries     int64 `json:"num_err_log_entries"`
		WarningTempTime      int64 `json:"warning_temp_time"`
		CriticalTempTime     int64 `json:"critical_temp_time"`
		CriticalWarning      int   `json:"critical_warning"`
	} `json:"nvme_smart_health_information_log"`

	// --- A: extra SMART depth ---
	LogicalBlockSize  int `json:"logical_block_size"`
	PhysicalBlockSize int `json:"physical_block_size"`
	FormFactor        *struct {
		Name string `json:"name"`
	} `json:"form_factor"`
	Trim struct {
		Supported bool `json:"supported"`
	} `json:"trim"`
	InterfaceSpeed *struct {
		Max struct {
			String string `json:"string"`
		} `json:"max"`
		Current struct {
			String string `json:"string"`
		} `json:"current"`
	} `json:"interface_speed"`

	ATASelfTestLog *struct {
		Standard *struct {
			Table []ataSelfTestRow `json:"table"`
		} `json:"standard"`
		Extended *struct {
			Table []ataSelfTestRow `json:"table"`
		} `json:"extended"`
		Table []ataSelfTestRow `json:"table"`
	} `json:"ata_smart_self_test_log"`

	ATAErrorLog *struct {
		Summary *struct {
			Table []ataErrorRow `json:"table"`
		} `json:"summary"`
		Extended *struct {
			Table []ataErrorRow `json:"table"`
		} `json:"extended"`
		Table []ataErrorRow `json:"table"`
	} `json:"ata_smart_error_log"`

	DeviceStatistics *struct {
		Pages []struct {
			Name  string `json:"name"`
			Table []struct {
				Name  string       `json:"name"`
				Value int64        `json:"value"`
				Flags devStatFlags `json:"flags"`
			} `json:"table"`
		} `json:"pages"`
	} `json:"ata_device_statistics"`

	// SCT temperature history: real smartctl -x -j exposes ata_sct_status
	// and temperature.lifetime_min/max; scttemp is kept for fixture compat.
	ATASCTStatus *struct {
		Temperature *struct {
			Current         int    `json:"current"`
			LifetimeMin     *int   `json:"lifetime_min"`
			LifetimeMax     *int   `json:"lifetime_max"`
			Min             *int   `json:"min"`
			Max             *int   `json:"max"`
			OverLimitCount  *int64 `json:"over_limit_count"`
			UnderLimitCount *int64 `json:"under_limit_count"`
		} `json:"temperature"`
	} `json:"ata_sct_status"`
	SCTTemp *struct {
		Current         int   `json:"current"`
		Max             int   `json:"max"`
		Min             int   `json:"min"`
		OverLimitCount  int64 `json:"over_limit_count"`
		UnderLimitCount int64 `json:"under_limit_count"`
	} `json:"scttemp"`

	// SATA PHY event counters: real smartctl -x -j uses sata_phy_event_counters;
	// ata_sata_phy_event_counters is accepted as a legacy/fixture alias.
	SATAPHYLog *ataPHYTable `json:"sata_phy_event_counters"`
	ATAPHYLog  *ataPHYTable `json:"ata_sata_phy_event_counters"`
}

type ataSelfTestRow struct {
	Type struct {
		Value  int    `json:"value"`
		String string `json:"string"`
	} `json:"type"`
	Status struct {
		Value  int    `json:"value"`
		String string `json:"string"`
		Passed *bool  `json:"passed"`
	} `json:"status"`
	LifetimeHours int64      `json:"lifetime_hours"`
	LBAFirstErr   *flexInt64 `json:"lba_of_first_error"`
}

type ataErrorRow struct {
	ErrorNumber      int    `json:"error_number"`
	LifetimeHours    int64  `json:"lifetime_hours"`
	Description      string `json:"description"`
	ErrorDescription string `json:"error_description"`
}

type ataPHYTable struct {
	Table []struct {
		ID    int    `json:"id"`
		Name  string `json:"name"`
		Value int64  `json:"value"`
	} `json:"table"`
}

// flexBytes decodes a byte count that smartctl may emit either as a raw
// integer (real smartctl 7.x nvme_total_capacity), numeric string, or an
// object {"bytes": N}.
type flexBytes int64

func (f *flexBytes) UnmarshalJSON(data []byte) error {
	s := strings.TrimSpace(string(data))
	if s == "" || s == "null" {
		*f = 0
		return nil
	}
	var n int64
	if err := json.Unmarshal(data, &n); err == nil {
		*f = flexBytes(n)
		return nil
	}
	var str string
	if err := json.Unmarshal(data, &str); err == nil {
		if v, err := strconv.ParseInt(strings.TrimSpace(str), 10, 64); err == nil {
			*f = flexBytes(v)
			return nil
		}
		return nil
	}
	var obj struct {
		Bytes int64 `json:"bytes"`
	}
	if err := json.Unmarshal(data, &obj); err == nil {
		*f = flexBytes(obj.Bytes)
		return nil
	}
	return nil
}

// flexInt64 decodes an integer or numeric string cleanly without failing the
// whole smartctl payload on unexpected representations.
type flexInt64 int64

func (f *flexInt64) UnmarshalJSON(data []byte) error {
	s := strings.TrimSpace(string(data))
	if s == "" || s == "null" {
		*f = 0
		return nil
	}
	var n int64
	if err := json.Unmarshal(data, &n); err == nil {
		*f = flexInt64(n)
		return nil
	}
	var str string
	if err := json.Unmarshal(data, &str); err == nil {
		if v, err := strconv.ParseInt(strings.TrimSpace(str), 0, 64); err == nil {
			*f = flexInt64(v)
		}
	}
	return nil
}

// devStatFlags decodes ata_device_statistics.pages[].table[].flags, which is a
// structured object in real smartctl 7.x JSON and an integer bitmask in older
// or hand-crafted fixtures.
type devStatFlags struct {
	Flagged bool
}

func (f *devStatFlags) UnmarshalJSON(data []byte) error {
	s := strings.TrimSpace(string(data))
	if s == "" || s == "null" {
		return nil
	}
	var n int
	if err := json.Unmarshal(data, &n); err == nil {
		f.Flagged = n&0x1 != 0
		return nil
	}
	var obj struct {
		Value                 int  `json:"value"`
		MonitoredConditionMet bool `json:"monitored_condition_met"`
	}
	if err := json.Unmarshal(data, &obj); err == nil {
		f.Flagged = obj.MonitoredConditionMet
		return nil
	}
	return nil
}

// ParseSmartctl converts smartctl -a -j output into a partially-filled Disk.
// Identity fields (interface type, bridge) are filled in by the collector
// which has the udev/lsusb context; this fills everything SMART-derived.
func ParseSmartctl(data []byte, d *model.Disk) error {
	var j smartctlJSON
	if err := json.Unmarshal(data, &j); err != nil {
		return err
	}

	if j.ModelName != "" {
		d.Model = j.ModelName
	}
	if j.SerialNumber != "" {
		d.Serial = j.SerialNumber
	}
	if j.Firmware != "" {
		d.Firmware = j.Firmware
	}
	if j.UserCapacity.Bytes > 0 {
		d.Capacity = j.UserCapacity.Bytes
	} else if int64(j.NVMeCapacity) > 0 {
		d.Capacity = int64(j.NVMeCapacity)
	}

	d.SmartSupported = j.SmartSupport.Available
	d.SmartEnabled = j.SmartSupport.Enabled
	if j.SmartStatus != nil {
		d.SmartOK = j.SmartStatus.Passed
	} else {
		d.SmartOK = false
	}
	// Treat SMART as available only when smartctl reports the support flag or
	// a usable health payload (NVMe log / ATA attribute table). A bare error
	// JSON from a failed probe must not be mistaken for readable SMART data.
	d.SmartAvail = j.SmartSupport.Available ||
		j.NVMeSmartHealthLog != nil ||
		(j.ATASmartAttributes != nil && len(j.ATASmartAttributes.Table) > 0)

	// Media type
	if j.NVMeSmartHealthLog != nil {
		d.Type = model.TypeNVMe
	} else if j.RotationRate > 0 {
		// Drive reports a spindle speed: definitely rotational (HDD).
		d.Type = model.TypeHDD
		d.Rotational = true
	} else if !d.Rotational {
		// rotation_rate == 0 is unreliable (some HDDs / USB bridges report 0
		// or omit it). Only trust it as "SSD" when lsblk did NOT already tell
		// us the device is rotational.
		d.Type = model.TypeSSD
		d.Rotational = false
	}

	if j.Temperature.Current > 0 {
		d.Temperature = j.Temperature.Current
	}
	if j.PowerOnTime.Hours > 0 {
		d.PowerOnHours = j.PowerOnTime.Hours
	}
	if j.PowerCycleCount > 0 {
		d.PowerCycles = j.PowerCycleCount
	}

	// ATA attribute table
	if t := j.ATASmartAttributes; t != nil {
		modelName := j.ModelName
		if modelName == "" {
			modelName = d.Model
		}
		vendor := vendorOf(modelName)
		d.Vendor = string(vendor)
		d.Attrs = make([]model.SmartAttr, 0, len(t.Table))
		for _, a := range t.Table {
			meta := AttrMetaFor(a.ID)
			cn := meta.Cn
			// Vendor-specific names fill in only when the drive reports a
			// generic "Unknown_Attribute"/"Unknown_SSD_Attribute" name. When the
			// drive gives a real name, prefer translating that name (avoids
			// mislabelling e.g. Phison attr233 which differs across controllers).
			if isUnknownAttrName(a.Name) {
				if vn := vendorAttrName(vendor, a.ID); vn != "" {
					cn = vn
				}
			} else if vn := knownAttrNameCn(a.Name); vn != "" {
				cn = vn
			}
			d.Attrs = append(d.Attrs, model.SmartAttr{
				ID:         a.ID,
				Name:       a.Name,
				Cn:         cn,
				Important:  meta.Important,
				Value:      a.Value,
				Worst:      a.Worst,
				Thresh:     a.Thresh,
				WhenFailed: a.WhenFailed,
				Raw:        a.Raw.String,
				RawValue:   a.Raw.Value,
			})
		}
		d.PercentUsed, d.PercentLifeRemain, d.TotalBytesWritten, d.WriteSource = deriveATALife(d.Attrs, vendor)
		// Vendor-aware life estimate. deriveVendorLife intentionally overrides
		// the generic deriveATALife result with the more authoritative
		// vendor-specific source (attr231/169/Samsung-TBW) when available, and
		// records the provenance in LifeSource.
		if remain, src, ok := deriveVendorLife(d, vendor, d.Attrs, int64(j.LogicalBlockSize)); ok {
			d.PercentLifeRemain = remain
			d.PercentUsed = clamp100(100 - remain)
			d.LifeSource = src
		}
	}

	// NVMe health log
	if nv := j.NVMeSmartHealthLog; nv != nil {
		d.PercentUsed = nv.PercentageUsed
		d.PercentLifeRemain = clamp100(100 - nv.PercentageUsed)
		if nv.PowerOnHours > 0 {
			d.PowerOnHours = nv.PowerOnHours
		}
		if nv.PowerCycles > 0 {
			d.PowerCycles = nv.PowerCycles
		}
		d.UnsafeShutdowns = nv.UnsafeShutdowns
		if nv.Temperature > 0 {
			d.Temperature = nv.Temperature
		}
		// NVMe data_units_written is in units of 1000 * 512 bytes.
		if nv.DataUnitsWritten > 0 {
			d.TotalBytesWritten = nv.DataUnitsWritten * 1000 * 512
			d.WriteSource = "NVMe data_units_written × 512000 字节"
		}
		// Expose the full health log for the NVMe SMART table.
		d.NVMe = &model.NVMeHealth{
			CriticalWarning:      nv.CriticalWarning,
			Temperature:          nv.Temperature,
			AvailableSpare:       nv.AvailableSpare,
			AvailableSpareThresh: nv.AvailableSpareThresh,
			PercentageUsed:       nv.PercentageUsed,
			DataUnitsRead:        nv.DataUnitsRead,
			DataUnitsWritten:     nv.DataUnitsWritten,
			HostReadCommands:     nv.HostReadCommands,
			HostWriteCommands:    nv.HostWriteCommands,
			ControllerBusyTime:   nv.ControllerBusyTime,
			PowerCycles:          nv.PowerCycles,
			PowerOnHours:         nv.PowerOnHours,
			UnsafeShutdowns:      nv.UnsafeShutdowns,
			MediaErrors:          nv.MediaErrors,
			NumErrLogEntries:     nv.NumErrLogEntries,
			WarningTempTime:      nv.WarningTempTime,
			CriticalTempTime:     nv.CriticalTempTime,
		}
	}

	// --- A: extra detail ---
	if j.LogicalBlockSize > 0 {
		d.LogicalSectorSize = j.LogicalBlockSize
	}
	if j.PhysicalBlockSize > 0 {
		d.PhysicalSectorSize = j.PhysicalBlockSize
	}
	if j.RotationRate > 0 {
		d.RotationRate = j.RotationRate
	}
	if j.FormFactor != nil && j.FormFactor.Name != "" {
		d.FormFactor = j.FormFactor.Name
	}
	d.TrimSupported = j.Trim.Supported

	// WWN / EUI-64 global identifier.
	d.WWN = buildWWN(j)

	// Write cache size and NCQ depth.
	if j.WriteCache != nil && j.WriteCache.Size > 0 {
		d.CacheSizeBytes = j.WriteCache.Size
	}
	if j.NCQDepth > 0 {
		d.NCQDepth = j.NCQDepth
	}
	if j.APMLevel > 0 {
		d.APMLevel = j.APMLevel
	} else if j.ATAApm != nil && j.ATAApm.Enabled && j.ATAApm.Level > 0 {
		d.APMLevel = j.ATAApm.Level
	}

	// SCT temperature history (real smartctl -x -j or legacy scttemp).
	if t := j.SCTTemp; t != nil {
		d.TempHistory = &model.TempHistory{
			Current:      t.Current,
			Max:          t.Max,
			Min:          t.Min,
			OverTempMin:  t.OverLimitCount,
			UnderTempMin: t.UnderLimitCount,
		}
	} else if j.ATASCTStatus != nil && j.ATASCTStatus.Temperature != nil {
		st := j.ATASCTStatus.Temperature
		th := &model.TempHistory{
			Current:      st.Current,
			Max:          -1,
			Min:          -1,
			OverTempMin:  -1,
			UnderTempMin: -1,
		}
		if st.LifetimeMax != nil {
			th.Max = *st.LifetimeMax
		} else if st.Max != nil {
			th.Max = *st.Max
		}
		if st.LifetimeMin != nil {
			th.Min = *st.LifetimeMin
		} else if st.Min != nil {
			th.Min = *st.Min
		}
		if st.OverLimitCount != nil {
			th.OverTempMin = *st.OverLimitCount
		}
		if st.UnderLimitCount != nil {
			th.UnderTempMin = *st.UnderLimitCount
		}
		if th.Current == 0 && j.Temperature.Current > 0 {
			th.Current = j.Temperature.Current
		}
		if th.Max > 0 || th.Min > 0 || th.Current > 0 {
			d.TempHistory = th
		}
	} else if j.Temperature.LifetimeMin != nil || j.Temperature.LifetimeMax != nil {
		th := &model.TempHistory{
			Current:      j.Temperature.Current,
			Max:          -1,
			Min:          -1,
			OverTempMin:  -1,
			UnderTempMin: -1,
		}
		if j.Temperature.LifetimeMax != nil {
			th.Max = *j.Temperature.LifetimeMax
		}
		if j.Temperature.LifetimeMin != nil {
			th.Min = *j.Temperature.LifetimeMin
		}
		d.TempHistory = th
	}

	// SATA PHY link error counters (real smartctl -x -j uses
	// sata_phy_event_counters; fall back to legacy ata_sata_phy_event_counters).
	phy := j.SATAPHYLog
	if phy == nil || len(phy.Table) == 0 {
		phy = j.ATAPHYLog
	}
	if phy != nil {
		for _, e := range phy.Table {
			d.SATAPhy = append(d.SATAPhy, model.SATAPhyEvent{
				Name:  e.Name,
				Cn:    phyEventCn(e.Name),
				Value: e.Value,
			})
		}
	}

	// Load/Unload cycle count (SMART 193) — HDD head parking wear.
	for _, a := range d.Attrs {
		if a.ID == 193 {
			d.LoadCycleCount = a.RawValue
		}
	}

	// E: link speed (SATA). interface_speed only appears for ATA/SATA devices,
	// so its presence is enough; NVMe/USB link is filled by the collector.
	if sp := j.InterfaceSpeed; sp != nil {
		cur := sp.Current.String
		max := sp.Max.String
		down := false
		// Compare the parsed Gb/s from the display strings; SMART enum values
		// are not needed and can disagree with the human-readable rate.
		curG, maxG := parseGbps(cur), parseGbps(max)
		if curG > 0 && maxG > 0 && curG < maxG {
			down = true
		}
		d.Link = &model.LinkInfo{
			Kind:       "SATA",
			Negotiated: cur,
			DeviceMax:  max,
			Downgraded: down,
		}
		if down {
			d.Link.Note = "协商速率低于设备最大速率，可能为线缆/端口/背板限制"
		}
	}

	// A: self-test log (latest first as reported). Real smartctl 7.x nests
	// entries under standard.table or extended.table.
	if st := j.ATASelfTestLog; st != nil {
		var rows []ataSelfTestRow
		switch {
		case st.Extended != nil && len(st.Extended.Table) > 0:
			rows = st.Extended.Table
		case st.Standard != nil && len(st.Standard.Table) > 0:
			rows = st.Standard.Table
		default:
			rows = st.Table
		}
		for _, e := range rows {
			typeCn := SelfTestTypeCn(e.Type.String)
			statusCn, passed := SelfTestStatusCn(e.Status.String)
			// smartctl's own passed flag takes precedence when present.
			if e.Status.Passed != nil {
				passed = *e.Status.Passed
			}
			entry := model.SelfTestEntry{
				Type:      e.Type.String,
				TypeCn:    typeCn,
				Status:    e.Status.String,
				StatusCn:  statusCn,
				Passed:    passed,
				LifetimeH: e.LifetimeHours,
			}
			if e.LBAFirstErr != nil {
				entry.LBAFirstErr = formatInt64(int64(*e.LBAFirstErr))
			}
			d.SelfTests = append(d.SelfTests, entry)
		}
	}

	// A: ATA error log. Real smartctl 7.x nests entries under summary.table
	// or extended.table.
	if el := j.ATAErrorLog; el != nil {
		var rows []ataErrorRow
		switch {
		case el.Extended != nil && len(el.Extended.Table) > 0:
			rows = el.Extended.Table
		case el.Summary != nil && len(el.Summary.Table) > 0:
			rows = el.Summary.Table
		default:
			rows = el.Table
		}
		for _, e := range rows {
			desc := e.Description
			if desc == "" {
				desc = e.ErrorDescription
			}
			d.ATAErrorLog = append(d.ATAErrorLog, model.ATAErrorEntry{
				ErrorNum:    e.ErrorNumber,
				LifetimeH:   e.LifetimeHours,
				Description: desc,
			})
		}
	}

	// A: device statistics (flatten pages).
	if ds := j.DeviceStatistics; ds != nil {
		for _, pg := range ds.Pages {
			for _, row := range pg.Table {
				name := pg.Name + " · " + row.Name
				d.DevStats = append(d.DevStats, model.DevStatEntry{
					Name:    name,
					Cn:      DevStatCn(name),
					Value:   formatInt64(row.Value),
					Flagged: row.Flags.Flagged,
				})
			}
		}
	}

	d.UsageYears = float64(d.PowerOnHours) / 24.0 / 365.0
	// SSD controller identification (display label).
	d.Controller = ControllerLabel(d)
	return nil
}

// parseGbps extracts the numeric rate from a string like "6.0 Gb/s" or
// "16.0GT/s". Returns 0 when unparseable.
func parseGbps(s string) float64 {
	s = strings.TrimSpace(s)
	var f float64
	for _, tok := range strings.Fields(s) {
		if v, err := strconv.ParseFloat(tok, 64); err == nil {
			f = v
			break
		}
	}
	return f
}

func formatInt64(v int64) string {
	return strconv.FormatInt(v, 10)
}

func clamp100(v int) int {
	if v < 0 {
		return 0
	}
	if v > 100 {
		return 100
	}
	return v
}

// writeUnitBytes returns the byte multiplier for a "total written" attribute
// raw value for a given vendor + attribute id. Phison attr241 is in GB, SMI
// attr241/245/246 are in 32MiB units, everything else defaults to 512B LBAs.
// This avoids the classic "write amount shown as a few MB" mis-parse.
func writeUnitBytes(vendor VendorKind, id int) int64 {
	switch vendor {
	case VendorPhison:
		if id == 241 {
			return 1024 * 1024 * 1024 // GB
		}
	case VendorSMI:
		if id == 241 || id == 245 || id == 246 {
			return 32 * 1024 * 1024 // 32MiB
		}
	}
	return 512 // LBA sectors (default)
}

// normalizedLifeRemain extracts remaining life percentage (0-100) from an
// ATA SMART attribute whose normalized Value tracks remaining health (100 -> 0).
// Falls back to RawValue only when normalized Value is absent (0) and the raw
// value is in 1..100, or returns 0 if the attribute explicitly failed.
func normalizedLifeRemain(a model.SmartAttr) (int, bool) {
	if a.Value > 0 && a.Value <= 100 {
		return a.Value, true
	}
	if a.Value == 0 {
		if a.WhenFailed != "" && a.WhenFailed != "-" {
			return 0, true
		}
		if a.RawValue > 0 && a.RawValue <= 100 {
			return int(a.RawValue), true
		}
	}
	return 0, false
}

// deriveATALife extracts SSD life / wear metrics from vendor ATA attributes.
// Attribute IDs and write units vary by vendor; we check the common ones.
func deriveATALife(attrs []model.SmartAttr, vendor VendorKind) (percentUsed, lifeRemain int, bytesWritten int64, writeSource string) {
	percentUsed, lifeRemain = -1, -1
	for _, a := range attrs {
		name := strings.ToLower(a.Name)
		switch a.ID {
		case 231: // Life_Left (Crucial/Intel/Kingston/Phison) or Temperature on some; check name
			if strings.Contains(name, "life") || strings.Contains(name, "ssd_life") {
				if rem, ok := normalizedLifeRemain(a); ok {
					lifeRemain = clamp100(rem)
				}
			}
		case 202: // Percent_Lifetime_Remain (Crucial: Value=remain, Raw=used) / Percent_Lifetime_Used
			if vendor == VendorSamsung {
				// Samsung ID 202 is SSD mode status, not wear/life.
				break
			}
			if strings.Contains(name, "remain") {
				if a.Value > 0 && a.Value <= 100 {
					lifeRemain = clamp100(a.Value)
				} else if a.RawValue >= 0 && a.RawValue <= 100 {
					// Crucial/Micron raw is percentage used (0..100).
					percentUsed = clamp100(a.RawValueToInt())
				}
			} else if strings.Contains(name, "life") || strings.Contains(name, "used") || strings.Contains(name, "wear") {
				if a.RawValue >= 0 && a.RawValue <= 100 {
					percentUsed = clamp100(a.RawValueToInt())
				} else if a.Value > 0 && a.Value <= 100 {
					lifeRemain = clamp100(a.Value)
				}
			}
		case 177: // Wear_Leveling_Count (Samsung): Value=remaining %, Raw=average P/E cycles
			if lifeRemain < 0 && percentUsed < 0 && (vendor == VendorSamsung || strings.Contains(name, "wear")) {
				if a.Value > 0 && a.Value <= 100 {
					lifeRemain = clamp100(a.Value)
				}
			}
		case 241: // Total_LBAs_Written
			bytesWritten = a.RawValue * writeUnitBytes(vendor, a.ID)
			writeSource = writeUnitDescription(vendor, a.ID)
		case 242: // Total_LBAs_Read (ignored for write life)
		}
		if strings.Contains(name, "total_lbas_written") || strings.Contains(name, "lifetime_writes") {
			if bytesWritten == 0 {
				bytesWritten = a.RawValue * writeUnitBytes(vendor, a.ID)
				writeSource = writeUnitDescription(vendor, a.ID)
			}
		}
		if strings.Contains(name, "percent_life_remaining") || strings.Contains(name, "ssd_life_left") {
			if rem, ok := normalizedLifeRemain(a); ok {
				lifeRemain = clamp100(rem)
			}
		}
		if strings.Contains(name, "percent_lifetime_used") || strings.Contains(name, "wear_range") {
			if a.RawValue >= 0 && a.RawValue <= 100 {
				percentUsed = clamp100(a.RawValueToInt())
			}
		}
	}
	// Reconcile: if we only have one of used/remain, derive the other.
	if percentUsed >= 0 && lifeRemain < 0 {
		lifeRemain = clamp100(100 - percentUsed)
	}
	if lifeRemain >= 0 && percentUsed < 0 {
		percentUsed = clamp100(100 - lifeRemain)
	}
	return
}

func writeUnitDescription(vendor VendorKind, id int) string {
	switch vendor {
	case VendorPhison:
		if id == 241 {
			return fmt.Sprintf("SMART attr%d × 1 GiB（Phison）", id)
		}
	case VendorSMI:
		if id == 241 || id == 245 || id == 246 {
			return fmt.Sprintf("SMART attr%d × 32 MiB（SMI）", id)
		}
	}
	return fmt.Sprintf("SMART attr%d × 512 字节（LBA）", id)
}
