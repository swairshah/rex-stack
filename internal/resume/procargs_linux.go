package resume

import (
	"os"
	"strconv"
	"strings"
)

// procArgs reads a process's arguments and environment from /proc. The
// environment is readable only for the user's own processes.
func procArgs(pid int) (argv, env []string) {
	dir := "/proc/" + strconv.Itoa(pid) + "/"
	split := func(name string) []string {
		raw, err := os.ReadFile(dir + name)
		if err != nil || len(raw) == 0 {
			return nil
		}
		return strings.Split(strings.TrimRight(string(raw), "\x00"), "\x00")
	}
	return split("cmdline"), split("environ")
}

// parentPID is a process's parent, from /proc/<pid>/stat.
func parentPID(pid int) (int, bool) {
	raw, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return 0, false
	}
	i := strings.LastIndexByte(string(raw), ')')
	f := strings.Fields(string(raw[i+1:]))
	if i < 0 || len(f) < 2 {
		return 0, false
	}
	n, err := strconv.Atoi(f[1])
	return n, err == nil
}
