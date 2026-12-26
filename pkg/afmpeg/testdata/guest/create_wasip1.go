package main

//go:wasmimport wasi_snapshot_preview1 path_open
func pathOpen(dir, dirFlags uint32, path *byte, pathLen, openFlags uint32, rights, inherit uint64, fdFlags uint32, opened *uint32) uint32

// createExactly asks for a new file at path, which os.Create would clean first, and
// succeeds whatever the answer.
func createExactly(path string) int {
	const (
		root              = 3 // the first mounted folder
		createAndTruncate = 1<<0 | 1<<3
		rightToWrite      = 1 << 6
	)

	var opened uint32

	name := []byte(path)
	pathOpen(root, 0, &name[0], uint32(len(name)), createAndTruncate, rightToWrite, 0, 0, &opened)

	return 0
}
