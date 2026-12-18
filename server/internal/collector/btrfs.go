package collector

import (
	"context"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"smartdisk/internal/model"
)

// btrfsErrRe parses one line of `btrfs device stats` output:
//
//	[/dev/mapper/trim_vol-0].write_io_errs    0
var btrfsErrRe = regexp.MustCompile(`\[([^\]]+)\]\.(\w+)\s+(\d+)`)

// btrfsStatsCache deduplicates `btrfs device stats <mount>` calls within a
// single collection pass so multi-disk pools only spawn btrfs once per mount.
type btrfsStatsCache struct {
	mu   sync.Mutex
	data map[string]map[string]*model.BtrfsErrors
}

func newBtrfsStatsCache() *btrfsStatsCache {
	return &btrfsStatsCache{data: map[string]map[string]*model.BtrfsErrors{}}
}

// fillBtrfsErrors queries `btrfs device stats` for each btrfs mount the disk
// backs and records the error counters for this disk's backing device.
// fnOS stacks physical disk -> partition -> md -> lvm -> btrfs; the btrfs
// device path is the lvm (/dev/mapper/...) node, resolved through the chain.
func (c *Collector) fillBtrfsErrors(ctx context.Context, d *model.Disk) {
	c.fillBtrfsErrorsCached(ctx, d, nil)
}

func (c *Collector) fillBtrfsErrorsCached(ctx context.Context, d *model.Disk, cache *btrfsStatsCache) {
	var firstErrs *model.BtrfsErrors
	var firstMount string
	for _, mp := range d.VolumePaths {
		dev, isBtrfs := chainDeviceAndBtrfsForMount(d, mp)
		if dev == "" || !isBtrfs {
			continue
		}
		errs := c.btrfsDeviceStatsCached(ctx, mp, dev, cache)
		if errs == nil {
			continue
		}
		if firstErrs == nil {
			cp := *errs
			firstErrs = &cp
			firstMount = mp
		}
		// Prefer surfacing a pool that actually has errors when a disk backs
		// multiple btrfs volumes.
		if errs.Total() > 0 {
			cp := *errs
			d.BtrfsErrs = &cp
			d.BtrfsMount = mp
			return
		}
	}
	if firstErrs != nil {
		d.BtrfsErrs = firstErrs
		d.BtrfsMount = firstMount
	}
}

// chainDeviceForMount returns the deepest chain node device path mounted at mp.
// Uses DevicePath (e.g. /dev/mapper/trim_vol-0) when populated, falling back to
// /dev/<name>. Keeps branch A separate from branch B on multi-fs disks.
func chainDeviceForMount(d *model.Disk, mp string) string {
	dev, _ := chainDeviceAndBtrfsForMount(d, mp)
	return dev
}

func chainDeviceAndBtrfsForMount(d *model.Disk, mp string) (string, bool) {
	bestDepth := -1
	bestName := ""
	bestPath := ""
	bestFs := ""
	for _, hop := range d.Chain {
		if hop.MountPoint == mp && hop.Depth >= bestDepth {
			bestDepth = hop.Depth
			bestName = hop.Name
			bestPath = hop.DevicePath
			bestFs = hop.FsType
		}
	}
	if bestName == "" && bestPath == "" {
		return "", false
	}
	dev := bestPath
	if dev == "" {
		dev = "/dev/" + bestName
	}
	// If lsblk reported fstype, only query btrfs mounts (works for any mount
	// path, not just /vol*). If fstype was absent (e.g. partial fixtures),
	// keep the /vol* and / heuristic.
	isBtrfs := strings.EqualFold(bestFs, "btrfs") ||
		(bestFs == "" && (strings.HasPrefix(mp, "/vol") || mp == "/"))
	return dev, isBtrfs
}

// btrfsDeviceStats runs `btrfs device stats <mount>` and returns the error
// counters for the device matching devPath (or the single device if the pool
// has exactly one, since fnOS single-device pools do).
func (c *Collector) btrfsDeviceStats(ctx context.Context, mount, devPath string) *model.BtrfsErrors {
	return c.btrfsDeviceStatsCached(ctx, mount, devPath, nil)
}

func (c *Collector) btrfsDeviceStatsCached(ctx context.Context, mount, devPath string, cache *btrfsStatsCache) *model.BtrfsErrors {
	var byDev map[string]*model.BtrfsErrors
	if cache != nil {
		cache.mu.Lock()
		cached, ok := cache.data[mount]
		cache.mu.Unlock()
		if ok {
			byDev = cached
		}
	}
	if byDev == nil {
		out, _, err := c.run.Run(ctx, "btrfs", "device", "stats", mount)
		if err != nil {
			if cache != nil {
				cache.mu.Lock()
				cache.data[mount] = map[string]*model.BtrfsErrors{}
				cache.mu.Unlock()
			}
			return nil
		}
		byDev = parseBtrfsStats(out)
		if cache != nil {
			cache.mu.Lock()
			cache.data[mount] = byDev
			cache.mu.Unlock()
		}
	}
	if len(byDev) == 0 {
		return nil
	}
	if e, ok := byDev[devPath]; ok {
		return e
	}
	if len(byDev) == 1 {
		for _, e := range byDev {
			return e
		}
	}
	return nil
}

func parseBtrfsStats(out string) map[string]*model.BtrfsErrors {
	byDev := map[string]*model.BtrfsErrors{}
	for _, line := range strings.Split(out, "\n") {
		m := btrfsErrRe.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		dev, field, val := m[1], m[2], m[3]
		n, _ := strconv.ParseInt(val, 10, 64)
		e := byDev[dev]
		if e == nil {
			e = &model.BtrfsErrors{}
			byDev[dev] = e
		}
		switch field {
		case "write_io_errs":
			e.WriteIOErrs = n
		case "read_io_errs":
			e.ReadIOErrs = n
		case "flush_io_errs":
			e.FlushIOErrs = n
		case "corruption_errs":
			e.CorruptionErrs = n
		case "generation_errs":
			e.GenerationErrs = n
		}
	}
	return byDev
}
