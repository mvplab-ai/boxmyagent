//go:build !linux || !amd64

package main

func main() { panic("proof guest requires Linux/amd64") }
