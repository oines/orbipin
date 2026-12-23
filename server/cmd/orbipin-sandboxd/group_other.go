//go:build !linux

package main

import "errors"

func newSlotGroup() (slotGroup, error) {
	return nil, errors.New("sandbox slot cgroups require Linux")
}
