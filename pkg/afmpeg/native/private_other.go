//go:build !unix

package native

// checkPrivate has nothing to check: no driver is published for these platforms.
func checkPrivate(string, int) error { return nil }

func ownFile(string, int) bool { return true }
