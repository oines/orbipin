package main

import (
	"errors"
	"strings"
)

// The recursive populated field is authoritative for the whole subtree.
// Missing or malformed status must never count as a successful cleanup.
func groupEmpty(events string) (bool, error) {
	for line := range strings.SplitSeq(events, "\n") {
		switch line {
		case "populated 0":
			return true, nil
		case "populated 1":
			return false, nil
		}
	}
	return false, errors.New("missing cgroup population status")
}
