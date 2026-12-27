// Operator-only NVIDIA qualification. Inspection cannot authorize allocation.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"boxmyagent/internal/gpu"
)

func main() {
	if e := run(); e != nil {
		fmt.Fprintln(os.Stderr, "GPU disabled:", e)
		os.Exit(1)
	}
}
func run() error {
	check := flag.Bool("check", false, "probe local hardware and drivers only")
	image := flag.String("image", "", "reviewed local image pinned by digest")
	work := flag.String("work", "", "private bounded qualification filesystem")
	out := flag.String("out", "", "new private certification file")
	disk := flag.Int("disk-mb", 8192, "maximum workspace filesystem size in MiB")
	flag.Parse()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	if *check {
		h, err := gpu.Probe(ctx)
		if err != nil {
			return err
		}
		fmt.Printf("Found %d supported GPUs. Compute proof still required.\n", len(h.Cards))
		return nil
	}
	if flag.NArg() != 0 || *image == "" || !filepath.IsAbs(*work) || !filepath.IsAbs(*out) || *disk <= 0 {
		return errors.New("supply --check or --image, absolute --work and --out")
	}
	dir, e := os.Lstat(*work)
	if e != nil || !dir.IsDir() || dir.Mode().Perm()&0077 != 0 {
		return errors.New("require private 0700 work directory")
	}
	if _, e = os.Lstat(*out); !os.IsNotExist(e) {
		return errors.New("choose a new evidence path")
	}
	proof, e := qualify(ctx, *image, *work, *disk)
	if e != nil {
		return e
	}
	f, e := os.CreateTemp(filepath.Dir(*out), ".gpu-")
	if e != nil {
		return e
	}
	defer os.Remove(f.Name())
	if e = json.NewEncoder(f).Encode(proof); e == nil {
		e = f.Sync()
	}
	ce := f.Close()
	if e != nil {
		return e
	}
	if ce != nil {
		return ce
	}
	if e = os.Link(f.Name(), *out); e != nil {
		return e
	}
	fmt.Printf("Qualified %d GPUs with the pinned image. The evidence expires in seven days.\n", len(proof.Verified))
	return nil
}
