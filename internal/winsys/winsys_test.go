//go:build windows

package winsys

import (
	"fmt"
	"os"
	"testing"
)

func TestClaimSlot(t *testing.T) {
	name := fmt.Sprintf(`Local\KiramekiTest-%d`, os.Getpid())
	if !claim(name) {
		t.Fatal("the first claim failed")
	}
	if claim(name) {
		t.Fatal("a second claim took the same slot")
	}
	ReleaseSingleInstance()
	if !claim(name) {
		t.Fatal("the slot was not free after release")
	}
	ReleaseSingleInstance()
}
