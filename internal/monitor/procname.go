package monitor

import (
	"bytes"
	"encoding/binary"
	"path/filepath"
	"strings"
)

// parseArgs reads the kern.procargs2 layout: argc, the executable's path,
// NUL padding, then argv.
func parseArgs(raw []byte) string {
	if len(raw) < 4 {
		return ""
	}
	argc := int(binary.LittleEndian.Uint32(raw))
	rest := raw[4:]
	// The executable's path, then NUL padding, then argv.
	i := bytes.IndexByte(rest, 0)
	if i < 0 {
		return ""
	}
	rest = bytes.TrimLeft(rest[i:], "\x00")
	var args []string
	for len(args) < argc && len(args) < 8 && len(rest) > 0 {
		j := bytes.IndexByte(rest, 0)
		if j < 0 {
			j = len(rest)
		}
		args = append(args, string(rest[:j]))
		rest = rest[min(j+1, len(rest)):]
	}
	return nameFromArgs(args)
}

// nameFromArgs names a process from its argv (see procName).
func nameFromArgs(args []string) string {
	if len(args) == 0 {
		return ""
	}
	name := filepath.Base(strings.TrimPrefix(args[0], "-"))
	if interpreter(name) {
		for _, a := range args[1:] {
			if a != "" && !strings.HasPrefix(a, "-") && strings.ContainsAny(a, "/.") {
				return name + " " + filepath.Base(a)
			}
		}
	}
	return name
}

func interpreter(name string) bool {
	for _, p := range []string{"node", "python", "Python", "bun", "deno", "ruby", "perl"} {
		if name == p || strings.HasPrefix(name, p+"3") {
			return true
		}
	}
	return false
}
