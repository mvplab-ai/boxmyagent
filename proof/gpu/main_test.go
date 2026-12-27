package main

import (
	"os/exec"
	"testing"
)

func TestWitnessContract(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("Python 3 required for CUDA witness protocol fixture")
	}
	if output, err := exec.Command("python3", "-B", "test_cuda.py").CombinedOutput(); err != nil {
		t.Fatalf("fixture failed: %s", output)
	}
}
