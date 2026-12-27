// Package main is a disposable guest init and test workload, never an API server.
package main

import (
	"bufio"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strings"
	"sync/atomic"
	"time"
)

// Only the digest survives in the agent's status. The worker samples the
// original witness independently from its private root before sending.
type releaseState struct {
	digest string
}

func (s *releaseState) apply(witness string, thaw func() error) error {
	if witness == "" || len(witness) > 64 || len(strings.Fields(witness)) != 1 {
		return errors.New("invalid release witness")
	}
	sum := sha256.Sum256([]byte(witness))
	digest := hex.EncodeToString(sum[:])
	if s.digest != "" {
		if digest != s.digest {
			return errors.New("release changed")
		}
		return nil
	}
	if err := thaw(); err != nil {
		return err
	}
	s.digest = digest
	return nil
}

func (s releaseState) status(result map[string]any) {
	result["witness_sha256"] = s.digest
	result["releases"] = 0
	if s.digest != "" {
		result["releases"] = 1
	}
}

func check(err error) {
	if err != nil {
		panic(err)
	}
}

func token() string {
	var b [16]byte
	rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

type observation struct {
	PID    int
	Marker string
	Count  uint64
	Input  string
}

// Each process holds a unique RAM-only marker. A reboot, exec or files fork
// cannot recreate these markers or the state of the live pipe and listener.
func observe() func(string) observation {
	id := token()
	var n atomic.Uint64
	go func() {
		for range time.Tick(25 * time.Millisecond) {
			n.Add(1)
		}
	}()
	return func(input string) observation { return observation{os.Getpid(), id, n.Load(), input} }
}

func foreground(in io.Reader, out io.Writer) {
	current := observe()
	sc := bufio.NewScanner(in)
	enc := json.NewEncoder(out)
	for sc.Scan() {
		check(enc.Encode(current(sc.Text())))
	}
	check(sc.Err())
}

func background() {
	current := observe()
	sock, err := net.Listen("unix", "/workspace/service.sock")
	check(err)
	go func() {
		for range time.Tick(100 * time.Millisecond) {
			check(os.WriteFile("/workspace/active.tmp", []byte(fmt.Sprint(current("").Count)), 0600))
			check(os.Rename("/workspace/active.tmp", "/workspace/active"))
		}
	}()
	for {
		c, e := sock.Accept()
		check(e)
		check(json.NewEncoder(c).Encode(current("")))
		c.Close()
	}
}

// The witness is an observation, not a prerequisite. An unthawed clone
// cannot have a child witness in the captured, pre-commit root image.
func pendingReceipt(op, marker, path string) string {
	value, err := os.ReadFile(path)
	if err != nil || len(value) == 0 {
		value = []byte("unreleased")
	}
	return op + " " + marker + " " + string(value)
}
