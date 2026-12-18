package smart

import (
	"regexp"
	"strings"

	"smartdisk/internal/model"
)

// usbBridge maps well-known USB storage bridge vendor:product IDs to a chip
// label and the smartctl SAT passthrough most likely to work. IDs are
// lowercase "vvvv:pppp".
type bridgeEntry struct {
	Chip         string
	Passthroughs []string
}

var usbBridgeDB = map[string]bridgeEntry{
	// JMicron
	"152d:0567": {Chip: "JMicron JMS567", Passthroughs: []string{"sat", "usbjmicron"}},
	"152d:0578": {Chip: "JMicron JMS578", Passthroughs: []string{"sat", "usbjmicron"}},
	"152d:0583": {Chip: "JMicron JMS583", Passthroughs: []string{"sntjmicron"}},
	"152d:2329": {Chip: "JMicron JM20329", Passthroughs: []string{"usbjmicron"}},
	// ASMedia
	"174c:1153": {Chip: "ASMedia ASM1153", Passthroughs: []string{"sat"}},
	"174c:55aa": {Chip: "ASMedia ASM1351/ASM235", Passthroughs: []string{"sat"}},
	"174c:2364": {Chip: "ASMedia ASM2364", Passthroughs: []string{"sntasmedia", "sat"}},
	// Realtek
	"0bda:9210": {Chip: "Realtek RTL9210", Passthroughs: []string{"sntrealtek"}},
	// Sunplus
	"04fc:0c25": {Chip: "Sunplus SPIF225/6", Passthroughs: []string{"usbsunplus"}},
	// Innostor
	"1f75:0621": {Chip: "Innostor IS621", Passthroughs: []string{"sat"}},
	// Cypress
	"04b4:6830": {Chip: "Cypress CY7C68300", Passthroughs: []string{"usbcypress"}},
	// Prolific
	"067b:2506": {Chip: "Prolific PL2506", Passthroughs: []string{"sat"}},
	"067b:2573": {Chip: "Prolific PL2573", Passthroughs: []string{"usbprolific"}},
	// Initio
	"13fd:0840": {Chip: "Initio INIC-1608", Passthroughs: []string{"sat"}},
	// VIA Labs
	"2109:0715": {Chip: "VIA VL715", Passthroughs: []string{"sat"}},
	"2109:0717": {Chip: "VIA VL717", Passthroughs: []string{"sat"}},
}

// passthroughOrder is the fallback probing order for unknown USB bridges.
var passthroughOrder = []string{
	"sat",
	"usbjmicron",
	"usbsunplus",
	"usbcypress",
	"usbprolific",
	"sntjmicron",
	"sntrealtek",
	"sntasmedia",
}

var lsusbRe = regexp.MustCompile(`(?i)ID\s+([0-9a-f]{4}):([0-9a-f]{4})\s+(.*)`)

// ParseLsusb parses `lsusb` output into vendor:product -> description.
func ParseLsusb(out string) map[string]string {
	m := map[string]string{}
	for _, ln := range strings.Split(out, "\n") {
		if mm := lsusbRe.FindStringSubmatch(ln); mm != nil {
			id := strings.ToLower(mm[1] + ":" + mm[2])
			m[id] = strings.TrimSpace(mm[3])
		}
	}
	return m
}

// BridgeFor returns the chip label and preferred passthrough for a
// vendor:product id, consulting lsusb output for a friendlier chip name.
func BridgeFor(vendorID, productID string, lsusb map[string]string) *model.BridgeInfo {
	if vendorID == "" || productID == "" {
		return nil
	}
	id := strings.ToLower(vendorID + ":" + productID)
	b := &model.BridgeInfo{VendorID: vendorID, ProductID: productID}
	if e, ok := usbBridgeDB[id]; ok {
		b.Chip = e.Chip
		if len(e.Passthroughs) > 0 {
			b.Passthrough = e.Passthroughs[0]
		}
	} else if desc, ok := lsusb[id]; ok && desc != "" {
		b.Chip = desc
	} else {
		b.Chip = "USB 桥接 " + id
	}
	return b
}

// PassthroughOrder returns the candidate smartctl -d values to try for a USB
// disk, preferring the known chip's protocol order first when present.
func PassthroughOrder(b *model.BridgeInfo) []string {
	if b == nil {
		return append([]string(nil), passthroughOrder...)
	}
	seen := map[string]bool{}
	var out []string
	add := func(p string) {
		p = strings.TrimSpace(p)
		if p == "" || seen[p] {
			return
		}
		seen[p] = true
		out = append(out, p)
	}
	if b.Passthrough != "" {
		add(b.Passthrough)
	}
	if b.VendorID != "" && b.ProductID != "" {
		id := strings.ToLower(b.VendorID + ":" + b.ProductID)
		if e, ok := usbBridgeDB[id]; ok {
			for _, p := range e.Passthroughs {
				add(p)
			}
		}
	}
	for _, p := range passthroughOrder {
		add(p)
	}
	return out
}
