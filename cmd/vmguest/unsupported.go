//go:build !linux || !amd64

package main

func main() { panic("microVM guest requires Linux x86-64") }
