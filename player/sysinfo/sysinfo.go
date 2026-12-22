package sysinfo

// sysinfo is the small system-information facade used by the player. It
// wraps github.com/shirou/gopsutil/v4.

import "time"

// VirtualMemoryStat mirrors the fields JukaHub uses.
type VirtualMemoryStat struct {
	Total       uint64
	Available   uint64
	Used        uint64
	UsedPercent float64
}

// InfoStat mirrors the host fields JukaHub uses.
type InfoStat struct {
	Hostname        string
	OS              string
	Platform        string
	PlatformVersion string
	KernelVersion   string
	Uptime          uint64
	BootTime        uint64
	Procs           uint32
}

// CPUInfoStat mirrors the CPU fields JukaHub uses.
type CPUInfoStat struct {
	ModelName string
	Cores     int32
	Mhz       float64
}

// CPUPercent returns CPU usage percentages.
type CPUPercentFunc func(interval time.Duration, percpu bool) ([]float64, error)

// DiskPartitionStat is one mounted filesystem.
type DiskPartitionStat struct {
	Device     string
	Mountpoint string
	Fstype     string
}

// DiskUsageStat is one filesystem's space.
type DiskUsageStat struct {
	Total       uint64
	Free        uint64
	Used        uint64
	UsedPercent float64
}

// IOCountersStat is one network interface's counters.
type IOCountersStat struct {
	Name      string
	BytesSent uint64
	BytesRecv uint64
}

// TimesStat holds cumulative CPU seconds for a process.
type TimesStat struct {
	User   float64
	System float64
}
