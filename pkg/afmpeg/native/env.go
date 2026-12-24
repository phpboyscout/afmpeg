package native

import (
	"slices"
	"strings"
)

// inheritedEnv names what the driver needs from the host's environment. An entry
// ending in "_" is a prefix. The driver parses untrusted media, so nothing else
// the service holds in its environment goes with it.
var inheritedEnv = []string{
	"AFMPEG_",        // the driver's own switches
	"LD_",            // how the loader finds the driver's libraries
	"MALLOC_",        // glibc allocator tuning
	"GLIBC_TUNABLES", // the same, in its newer form
	"TZ", "TZDIR",    // drawtext can print the local time
}

// WithInheritedEnv passes more of the host's environment variables to the driver,
// by name. By default it gets only its own AFMPEG_ switches and what the C
// library needs: LD_, MALLOC_, GLIBC_TUNABLES, TZ and TZDIR.
func WithInheritedEnv(names ...string) Option {
	return func(b *Backend) { b.extraEnv = append(b.extraEnv, names...) }
}

// driverEnv returns the entries of host that the driver is given.
func driverEnv(host, extra []string) []string {
	var env []string

	for _, entry := range host {
		name, _, _ := strings.Cut(entry, "=")

		allowed := slices.ContainsFunc(inheritedEnv, func(want string) bool {
			return name == want || strings.HasSuffix(want, "_") && strings.HasPrefix(name, want)
		})
		if allowed || slices.Contains(extra, name) {
			env = append(env, entry)
		}
	}

	return env
}
