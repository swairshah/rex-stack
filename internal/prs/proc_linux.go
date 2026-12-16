package prs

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
