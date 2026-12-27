package gpu

import _ "embed"

//go:embed cuda.py
var witness string

// Workload is a fixed trusted probe, never an operator-supplied command.
// Isolated Python startup excludes workspace imports and PYTHONPATH.
func Workload(ids []string) []string {
	return append([]string{"/usr/bin/python3", "-I", "-S", "-c", witness}, ids...)
}
