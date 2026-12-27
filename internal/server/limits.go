package server

import (
	"encoding/json"
	"errors"
	"io"
	"time"
)

// Limits are operator-controlled ceilings. A project never widens a host
// budget. An omitted ceiling inherits the host setting.
type Limits struct {
	CPU      int `json:"cpu"`
	MemoryMB int `json:"memory_mb"`
	DiskMB   int `json:"disk_mb"`
	Boxes    int `json:"sandboxes"`
	Writes   int `json:"writes_per_minute"`
}

func LoadLimits(r io.Reader) (map[string]Limits, error) {
	d := json.NewDecoder(r)
	d.DisallowUnknownFields()
	var limits map[string]Limits
	if d.Decode(&limits) != nil || limits == nil || d.Decode(new(any)) != io.EOF {
		return nil, errors.New("invalid project limits")
	}
	for project, v := range limits {
		if !namePattern.MatchString(project) || v.CPU < 0 || v.MemoryMB < 0 || v.DiskMB < 0 || v.Boxes < 0 || v.Writes < 0 {
			return nil, errors.New("invalid project or negative limit")
		}
	}
	return limits, nil
}
func (s *Server) limits(project string) Limits {
	v := s.ProjectLimits[project]
	capAt := func(value, host int) int {
		if value <= 0 {
			return host
		}
		return min(value, host)
	}
	return Limits{capAt(v.CPU, s.MaxCPU), capAt(v.MemoryMB, s.MaxMemoryMB), capAt(v.DiskMB, s.MaxDiskMB), capAt(v.Boxes, s.MaxBoxes), v.Writes}
}
func (q *request) checkProject(b *box, count int) {
	allowed := q.limits(q.p.ID)
	for _, other := range q.p.Boxes {
		if other.State == "destroyed" {
			continue
		}
		allowed.Boxes--
		allowed.CPU -= other.CPU
		allowed.MemoryMB -= other.Memory
		allowed.DiskMB -= other.Disk
	}
	if allowed.Boxes < count || allowed.CPU < count*b.CPU || allowed.MemoryMB < count*b.Memory || allowed.DiskMB < count*b.Disk {
		fail(429, "capacity", "project resource limit reached")
	}
}

// Use durable retry record timestamps so restarts do not
// reset the budget. Allow operations that revoke access or free capacity.
func (q *request) rateLimit() {
	budget := q.limits(q.p.ID).Writes
	if budget == 0 || q.method == "DELETE" || q.part(2) == "cancel" || q.part(2) == "signal" || q.part(2) == "stop" || q.part(2) == "network" || q.part(2) == "http-exception" {
		return
	}
	var count int
	check(q.db.QueryRow("SELECT COUNT(*) FROM retries WHERE project=? AND expiry>?", q.p.ID, now().Add(24*time.Hour-time.Minute).Unix()).Scan(&count))
	if count >= budget {
		fail(429, "rate_limit", "project write limit reached, retry after one minute")
	}
}
