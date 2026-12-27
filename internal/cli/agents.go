package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"time"
)

// Poll short cursor requests so a temporary network failure never causes
// the session to be submitted twice. Human follow emits one JSON event per
// line. Machine mode returns a single bounded result.
func (c *client) sessionEvents(id string, after int, follow bool) (object, error) {
	var history []any
	total := 0
	for {
		page, e := c.get(fmt.Sprintf("/sessions/%s/events?after_seq=%d", id, after))
		if e != nil || !follow {
			return page, e
		}
		items, ok := page["items"].([]any)
		if !ok {
			return nil, errors.New("missing session events")
		}
		for _, item := range items {
			event, _ := item.(map[string]any)
			seq := integer(event["seq"])
			if seq <= after {
				return nil, errors.New("non-advancing event sequence")
			}
			if c.json {
				b, e := json.Marshal(event)
				if e != nil {
					return nil, e
				}
				total += len(b)
				if total > 32<<20 {
					return nil, errors.New("session events exceed 32 MiB. Read a page without --follow and resume by --after-seq")
				}
				history = append(history, event)
			} else if e := json.NewEncoder(os.Stdout).Encode(event); e != nil {
				return nil, e
			}
			after = seq
		}
		state := field(page, "state")
		if state == "idle" || state == "terminated" {
			if !c.json {
				return nil, nil
			}
			if history != nil {
				page["items"] = history
			}
			return page, nil
		}
		if state != "running" && state != "rescheduling" {
			return nil, errors.New("unknown session state")
		}
		if e := c.waitTick(250 * time.Millisecond); e != nil {
			return nil, e
		}
	}
}
