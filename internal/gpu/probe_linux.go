package gpu

import (
	"context"
	"crypto/sha256"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"syscall"
	"time"
)

type daemonInfo struct {
	ID, OSType, KernelVersion, ServerVersion string
	Runtimes                                 map[string]struct {
		Path string   `json:"path"`
		Args []string `json:"runtimeArgs"`
	}
}

func engineInfo(ctx context.Context) (daemonInfo, error) {
	var info daemonInfo
	tr := &http.Transport{DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", "/var/run/docker.sock")
	}}
	defer tr.CloseIdleConnections()
	req, err := http.NewRequestWithContext(ctx, "GET", "http://docker/v1.48/info", nil)
	if err != nil {
		return info, err
	}
	res, err := tr.RoundTrip(req)
	if err != nil {
		return info, errors.New("local Docker Engine unavailable")
	}
	defer res.Body.Close()
	if res.StatusCode != 200 || json.NewDecoder(io.LimitReader(res.Body, 2<<20)).Decode(&info) != nil {
		return info, errors.New("Docker runtime configuration unavailable")
	}
	return info, nil
}
func fileHash(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() || st.Mode()&0022 != 0 || st.Mode()&0111 == 0 {
		return "", errors.New("invalid host executable")
	}
	stat, ok := st.Sys().(*syscall.Stat_t)
	if !ok || stat.Uid != 0 {
		return "", errors.New("require root-owned host tools")
	}
	h := sha256.New()
	if _, err = io.Copy(h, f); err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", h.Sum(nil)), nil
}
func run(ctx context.Context, tool string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, tool, args...)
	cmd.Env = []string{"LC_ALL=C", "PATH=/usr/local/bin:/usr/bin:/bin"}
	out, err := cmd.Output()
	if err != nil || len(out) == 0 || len(out) > 1<<20 {
		return "", fmt.Errorf("cannot verify %s", filepath.Base(tool))
	}
	return strings.TrimSpace(string(out)), nil
}

var supportedCard = regexp.MustCompile(`^(?:NVIDIA |Tesla )?(T4|L4|A10G|A100|H100)(?:[ -].*)?$`)

func inventory(raw, drivers string) ([]Card, error) {
	rows, err := csv.NewReader(strings.NewReader(raw)).ReadAll()
	if err != nil || len(rows) == 0 || len(rows) > 64 {
		return nil, ErrUnavailable
	}
	cards := make([]Card, 0, len(rows))
	for _, fields := range rows {
		if len(fields) != 4 {
			return nil, ErrUnavailable
		}
		for i := range fields {
			fields[i] = strings.TrimSpace(fields[i])
		}
		c := Card{fields[0], fields[1], fields[2]}
		if !uuid.MatchString(c.UUID) || !supportedCard.MatchString(c.Model) || !supportedDriver(c.Driver, drivers) || (fields[3] != "Disabled" && fields[3] != "[N/A]") {
			return nil, errors.New("unsupported NVIDIA model, driver or partitioning mode")
		}
		cards = append(cards, c)
	}
	sort.Slice(cards, func(i, j int) bool { return cards[i].UUID < cards[j].UUID })
	for i := 1; i < len(cards); i++ {
		if cards[i-1].UUID == cards[i].UUID {
			return nil, ErrUnavailable
		}
	}
	return cards, nil
}

// Probe observes the actual local engine and its named runsc binary. Only
// direct runsc with explicit nvproxy and supported driver versions qualifies.
func Probe(ctx context.Context) (Host, error) {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	var h Host
	info, err := engineInfo(ctx)
	if err != nil {
		return h, err
	}
	rt := info.Runtimes["runsc"]
	if info.OSType != "linux" || info.ServerVersion == "" || info.KernelVersion == "" || info.ID == "" || (rt.Path != "/usr/bin/runsc" && rt.Path != "/usr/local/bin/runsc") || !validArgs(rt.Args) {
		return h, errors.New("expected Docker Engine with direct runsc and restricted --nvproxy")
	}
	h.Architecture = runtime.GOARCH
	h.Kernel = info.KernelVersion
	h.Engine = info.ServerVersion
	h.DaemonID = info.ID
	h.Args = rt.Args
	if h.RunscHash, err = fileHash(rt.Path); err != nil {
		return h, err
	}
	if h.Runsc, err = run(ctx, rt.Path, "--version"); err != nil {
		return h, err
	}
	const toolkit = "/usr/bin/nvidia-container-cli"
	if h.ToolkitHash, err = fileHash(toolkit); err != nil {
		return h, err
	}
	if h.HookHash, err = fileHash("/usr/bin/nvidia-container-runtime-hook"); err != nil {
		return h, err
	}
	if h.Toolkit, err = run(ctx, toolkit, "--version"); err != nil {
		return h, err
	}
	supported, err := run(ctx, rt.Path, "nvproxy", "list-supported-drivers")
	if err != nil {
		return h, err
	}
	raw, err := run(ctx, "/usr/bin/nvidia-smi", "--query-gpu=uuid,name,driver_version,mig.mode.current", "--format=csv,noheader,nounits")
	if err != nil {
		return h, err
	}
	h.Cards, err = inventory(raw, supported)
	return h, err
}
