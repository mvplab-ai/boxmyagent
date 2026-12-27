// boxmyagentd is the single-host operator and controller entry point.
package main

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"boxmyagent/internal/agent"
	"boxmyagent/internal/buildinfo"
	"boxmyagent/internal/ingress"
	"boxmyagent/internal/server"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}
func run() error {
	if handled, err := buildinfo.Report(os.Stdout, "boxmyagentd", os.Args[1:]); handled {
		return err
	}
	if len(os.Args) < 2 {
		return errors.New("usage: boxmyagentd init|serve|backup|restore|version [flags]")
	}
	action := os.Args[1]
	args := flag.NewFlagSet(action, flag.ExitOnError)
	var c server.Config
	args.StringVar(&c.Dir, "data", "", "private controller directory")
	key := args.String("master-key", "", "path to a 32-byte file outside --data")
	project := args.String("project", "default", "project to bootstrap")
	addr := args.String("listen", "127.0.0.1:8787", "API listener")
	cert := args.String("tls-cert", "", "server certificate")
	tlsKey := args.String("tls-key", "", "server TLS key")
	models := args.String("models", "", "private operator inference allowlist")
	args.StringVar(&c.GPUProof, "gpu-proof", "", "verified NVIDIA and runsc qualification record")
	args.StringVar(&c.Kubernetes, "kubernetes", "", "qualified project provider configuration")
	args.StringVar(&c.FirecrackerSocket, "firecracker-socket", "", "private Firecracker supervisor socket for offline qualification")
	args.BoolVar(&c.LiveFork, "live-fork", false, "enable live cloning on a qualified offline Firecracker host")
	limits := args.String("project-limits", "", "operator JSON per-project budgets")
	images := args.String("images", "", "operator-approved JSON name to digest mapping")
	args.StringVar(&c.Image, "image", "python-tests", "default reviewed image alias")
	args.StringVar(&c.Backend, "backend", "gvisor", "gvisor, kubernetes, firecracker, docker or local")
	args.BoolVar(&c.Dev, "dev", false, "allow a development backend or offline Firecracker qualification")
	args.BoolVar(&c.Egress, "verified-egress", false, "enable inspected egress only on an independently qualified host")
	args.IntVar(&c.MaxCPU, "cpu", 8, "host vCPU budget")
	args.IntVar(&c.MaxMemoryMB, "memory-mb", 8192, "host RAM budget")
	args.IntVar(&c.MaxDiskMB, "disk-mb", 81920, "host workspace budget")
	args.IntVar(&c.ReserveMB, "reserve-mb", 1024, "minimum free control space")
	args.IntVar(&c.MaxBoxes, "max-boxes", 8, "maximum allocated sandboxes")
	backup := args.String("backup", "", "offline backup directory")
	args.BoolVar(&c.LocalPythonCache, "local-python-cache", false, "prepare read-only Python standard library bytecode for local development")
	args.Parse(os.Args[2:])
	if c.LocalPythonCache && action != "serve" {
		return errors.New("--local-python-cache is only available with serve")
	}
	if args.NArg() != 0 || c.Dir == "" || *key == "" {
		return errors.New("supply --data and --master-key")
	}
	if os.Geteuid() == 0 {
		return errors.New("use an unprivileged service account")
	}
	syscall.Umask(0077)
	abs, e := filepath.Abs(c.Dir)
	if e != nil {
		return e
	}
	keyPath, e := filepath.Abs(*key)
	if e != nil {
		return e
	}
	if rel, e := filepath.Rel(abs, keyPath); e != nil || filepath.IsLocal(rel) {
		return errors.New("master key must be outside data")
	}
	if action == "init" {
		if _, err := os.Lstat(*key); errors.Is(err, os.ErrNotExist) {
			if _, e := os.Stat(filepath.Join(abs, "controller.sqlite")); !os.IsNotExist(e) {
				return errors.New("existing installation requires original master key")
			}
			f, e := os.OpenFile(*key, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
			if e != nil {
				return e
			}
			data := make([]byte, 32)
			rand.Read(data)
			_, e = f.Write(data)
			ce := f.Close()
			if e != nil {
				return e
			}
			if ce != nil {
				return ce
			}
		}
	}
	st, e := os.Lstat(*key)
	if e != nil || !st.Mode().IsRegular() || st.Mode().Perm()&0077 != 0 || st.Size() != 32 {
		return errors.New("require private 32-byte master key file")
	}
	c.Master, e = os.ReadFile(*key)
	if e != nil {
		return e
	}
	c.Models, e = agent.Load(*models)
	if e != nil {
		return e
	}
	if *limits != "" {
		f, err := os.Open(*limits)
		if err != nil {
			return err
		}
		c.ProjectLimits, e = server.LoadLimits(f)
		f.Close()
		if e != nil {
			return e
		}
	}
	if *images != "" {
		data, e := os.ReadFile(*images)
		if e != nil {
			return e
		}
		if e = json.Unmarshal(data, &c.Images); e != nil {
			return e
		}
	}
	if action == "restore" {
		return server.Restore(c, *backup)
	}
	if action != "init" {
		if _, e = os.Stat(filepath.Join(abs, "controller.sqlite")); e != nil {
			return errors.New("initialize controller first")
		}
	}
	// A stop during optional cache preparation must still run Server.Close.
	ctx := context.Background()
	if action == "serve" {
		var stop context.CancelFunc
		ctx, stop = signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
		defer stop()
	}
	s, e := server.Open(c)
	if e != nil {
		return e
	}
	defer s.Close()
	if ctx.Err() != nil {
		return nil
	}
	switch action {
	case "init":
		token, e := s.Bootstrap(*project)
		if e != nil {
			return e
		}
		fmt.Println(token)
		return nil
	case "backup":
		return s.Backup(*backup)
	case "serve":
	default:
		return errors.New("expected init, serve, backup or restore")
	}
	host, _, e := net.SplitHostPort(*addr)
	if e != nil {
		return e
	}
	if c.Backend == "firecracker" && !net.ParseIP(host).IsLoopback() {
		return errors.New("Firecracker qualification is restricted to loopback")
	}
	if *cert == "" && (!net.ParseIP(host).IsLoopback() || !c.Dev) || (*cert == "") != (*tlsKey == "") {
		return errors.New("TLS required except for explicit loopback development")
	}
	if e = s.Reconcile(); e != nil {
		return e
	}
	s.Maintain()
	srv := http.Server{Addr: *addr, Handler: ingress.LimitBodies(s), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 90 * time.Second, IdleTimeout: 90 * time.Second, MaxHeaderBytes: 16384, TLSConfig: &tls.Config{MinVersion: tls.VersionTLS12}}

	go func() {
		<-ctx.Done()
		deadline, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		srv.Shutdown(deadline)
	}()
	if *cert != "" {
		e = srv.ListenAndServeTLS(*cert, *tlsKey)
	} else {
		e = srv.ListenAndServe()
	}
	if errors.Is(e, http.ErrServerClosed) {
		return nil
	}
	return e
}
