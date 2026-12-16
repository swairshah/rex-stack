package monitor

import (
	"bufio"
	"bytes"
	"os"
	"strconv"
	"strings"
)

// Linux reports CPU time and start times in clock ticks (USER_HZ), which is
// 100 on every mainstream architecture.
const clockTick = 100

// usage is what one process has used since it started.
type usage struct {
	cpu         float64 // nanoseconds
	mem         uint64  // bytes resident
	read, write uint64  // bytes
	energy      uint64  // nanojoules; Linux has no per-process figure
}

// statFields returns /proc/<pid>/stat after the command name, which may hold
// spaces and parentheses: field 3 (state) is index 0.
func statFields(pid int) []string {
	raw, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return nil
	}
	i := bytes.LastIndexByte(raw, ')')
	if i < 0 {
		return nil
	}
	return strings.Fields(string(raw[i+1:]))
}

func field(f []string, i int) uint64 {
	if i >= len(f) {
		return 0
	}
	n, _ := strconv.ParseUint(f[i], 10, 64)
	return n
}

// keyed reads "Key: value [kB]" lines, scaling kB to bytes.
func keyed(path string) map[string]uint64 {
	out := map[string]uint64{}
	f, err := os.Open(path)
	if err != nil {
		return out
	}
	defer f.Close()
	s := bufio.NewScanner(f)
	for s.Scan() {
		k, v, ok := strings.Cut(s.Text(), ":")
		if !ok {
			continue
		}
		parts := strings.Fields(v)
		if len(parts) == 0 {
			continue
		}
		n, err := strconv.ParseUint(parts[0], 10, 64)
		if err != nil {
			continue
		}
		if len(parts) > 1 && parts[1] == "kB" {
			n *= 1024
		}
		out[strings.TrimSpace(k)] = n
	}
	return out
}

func readUsage(pid int) (usage, bool) {
	f := statFields(pid)
	if len(f) < 20 {
		return usage{}, false
	}
	ticks := field(f, 11) + field(f, 12) // utime + stime
	u := usage{cpu: float64(ticks) * 1e9 / clockTick}
	u.mem = keyed("/proc/" + strconv.Itoa(pid) + "/status")["VmRSS"]
	io := keyed("/proc/" + strconv.Itoa(pid) + "/io")
	u.read, u.write = io["read_bytes"], io["write_bytes"]
	return u, true
}

func threadCount(pid int) int { return int(field(statFields(pid), 17)) }

func exePath(pid int) string {
	p, err := os.Readlink("/proc/" + strconv.Itoa(pid) + "/exe")
	if err != nil {
		return ""
	}
	return strings.TrimSuffix(p, " (deleted)")
}

// coreTicks reads each core's busy and total ticks.
func coreTicks() (busy, total []uint64) {
	f, err := os.Open("/proc/stat")
	if err != nil {
		return nil, nil
	}
	defer f.Close()
	s := bufio.NewScanner(f)
	for s.Scan() {
		parts := strings.Fields(s.Text())
		if len(parts) < 8 || !strings.HasPrefix(parts[0], "cpu") || parts[0] == "cpu" {
			continue
		}
		v := make([]uint64, len(parts)-1)
		for i := range v {
			v[i], _ = strconv.ParseUint(parts[i+1], 10, 64)
		}
		// user nice system idle iowait irq softirq steal
		b := v[0] + v[1] + v[2] + v[5] + v[6]
		if len(v) > 7 {
			b += v[7]
		}
		busy, total = append(busy, b), append(total, b+v[3]+v[4])
	}
	return busy, total
}

// memory is the machine's memory, in the parts the monitor shows: app
// (anonymous), wired (kernel), compressed (zswap) and cached.
type memory struct {
	app, wired, compressed, cached, total uint64
	swap                                  uint64
	pressure                              int // 1 normal, 2 warning, 4 critical
}

func (m memory) used() uint64 { return m.app + m.wired + m.compressed }

func readMemory() memory {
	k := keyed("/proc/meminfo")
	m := memory{
		total:      k["MemTotal"],
		app:        k["AnonPages"] + k["Shmem"],
		wired:      k["KernelStack"] + k["PageTables"] + k["SUnreclaim"],
		compressed: k["Zswap"],
		cached:     k["Cached"] + k["Buffers"] + k["SReclaimable"] - min(k["Shmem"], k["Cached"]+k["Buffers"]+k["SReclaimable"]),
		swap:       k["SwapTotal"] - min(k["SwapFree"], k["SwapTotal"]),
	}
	m.pressure = pressure()
	return m
}

// pressure maps the kernel's memory pressure stall averages to the levels
// macOS reports.
func pressure() int {
	raw, err := os.ReadFile("/proc/pressure/memory")
	if err != nil {
		return 0
	}
	level := 1
	for _, line := range strings.Split(string(raw), "\n") {
		parts := strings.Fields(line)
		if len(parts) < 2 {
			continue
		}
		avg, _ := strconv.ParseFloat(strings.TrimPrefix(parts[1], "avg10="), 64)
		switch {
		case parts[0] == "full" && avg >= 10:
			level = 4
		case parts[0] == "some" && avg >= 10 && level < 2:
			level = 2
		}
	}
	return level
}

// ident names a process. A pid with another start time is another process.
type ident struct {
	pid   int
	start int64 // microseconds since boot
}

type entry struct {
	id   ident
	ppid int
}

// table lists every process with its parent.
func table() ([]entry, error) {
	dirs, err := os.ReadDir("/proc")
	if err != nil {
		return nil, err
	}
	out := make([]entry, 0, len(dirs))
	for _, d := range dirs {
		pid, err := strconv.Atoi(d.Name())
		if err != nil {
			continue
		}
		f := statFields(pid)
		if len(f) < 20 {
			continue
		}
		out = append(out, entry{
			id:   ident{pid: pid, start: int64(field(f, 19)) * (1e6 / clockTick)},
			ppid: int(field(f, 1)),
		})
	}
	return out, nil
}

// procName names a process by its argv[0]; see nameFromArgs.
func procName(pid int) string {
	raw, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/cmdline")
	if err != nil {
		return ""
	}
	args := strings.Split(strings.TrimRight(string(raw), "\x00"), "\x00")
	if len(args) > 8 {
		args = args[:8]
	}
	return nameFromArgs(args)
}

// procStart is a process's start time in microseconds since boot, as table
// records it.
func procStart(pid int) (int64, bool) {
	f := statFields(pid)
	if len(f) < 20 {
		return 0, false
	}
	return int64(field(f, 19)) * (1e6 / clockTick), true
}

// zombie says whether pid has exited but not been reaped.
func zombie(pid int) bool {
	f := statFields(pid)
	return len(f) > 0 && f[0] == "Z"
}
