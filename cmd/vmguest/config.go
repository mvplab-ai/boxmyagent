// Package main boots the offline boxmyagent microVM with a private
// management channel and a new ext4 workspace.
package main

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var ownerID = regexp.MustCompile("^[0-9a-f]{64}$")

func liveBoot(line string) (bool, error) {
	enabled := false
	for _, field := range strings.Fields(line) {
		if strings.HasPrefix(field, "abx.live=") {
			if enabled || field != "abx.live=1" {
				return false, errors.New("invalid or duplicate live mode")
			}
			enabled = true
		}
	}
	return enabled, nil
}

func bootOwner(line string) (string, error) {
	var owner string
	for _, field := range strings.Fields(line) {
		if value, found := strings.CutPrefix(field, "abx.owner="); found {
			if owner != "" || !ownerID.MatchString(value) {
				return "", errors.New("invalid or duplicated boot identity")
			}
			owner = value
		}
	}
	if owner == "" {
		return "", errors.New("missing boot identity")
	}
	return owner, nil
}

// The controller imports a verified mirror after boot. A nonempty volume
// could contain a previous writer's data and must never be repurposed.
func prepareFreshWorkspace(root string) error {
	entries, err := os.ReadDir(root)
	if err != nil || len(entries) == 0 {
		return err
	}
	if len(entries) != 1 || entries[0].Name() != "lost+found" || !entries[0].IsDir() {
		return errors.New("workspace disk not fresh")
	}
	return os.Remove(filepath.Join(root, "lost+found"))
}
