package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sreenivas-sadhu-prabhakara/fastag-toll-reconciliation-overcharge/internal/toll"
)

// Trap 23: a damaged file must be refused, never opened as an empty book.
func TestDamagedFilesAreRefused(t *testing.T) {
	for name, body := range map[string]string{"empty": "", "null": "null", "braces": "{}", "cut": `{"settings":{"duplicateMinutes":30},"txns":[{"key":"a`, "other": `{"permits":[]}`} {
		path := filepath.Join(t.TempDir(), "book.json")
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := OpenStore(path); err == nil {
			t.Errorf("%s: a damaged file opened", name)
		}
	}
}

func TestSaveRoundTripAndFailedWriteKeepsMemory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "book.json")
	s, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err == nil {
		t.Fatal("opening must not create the file")
	}
	if err := s.Write(func(b *toll.Book) error { return b.PutVehicle(toll.Vehicle{Reg: "MH12AB1234", Class: "2 axle"}) }); err != nil {
		t.Fatal(err)
	}
	if err := s.Write(func(b *toll.Book) error {
		_ = b.PutVehicle(toll.Vehicle{Reg: "KA01", Class: "x"})
		return os.ErrInvalid
	}); err == nil {
		t.Fatal("want the error back")
	}
	again, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	again.Read(func(b *toll.Book) { n = len(b.Vehicles) })
	s.Read(func(b *toll.Book) {
		if len(b.Vehicles) != 1 {
			t.Fatal("a failed write changed memory")
		}
	})
	if n != 1 {
		t.Fatalf("reloaded %d trucks", n)
	}
	info, _ := os.Stat(path)
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("file mode %v", info.Mode().Perm())
	}
	raw, _ := os.ReadFile(path)
	if !strings.Contains(string(raw), "MH12AB1234") {
		t.Fatal("not saved")
	}
}

func TestSaveFailureLeavesMemory(t *testing.T) {
	dir := t.TempDir()
	s, err := OpenStore(filepath.Join(dir, "sub", "book.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "sub"), []byte("x"), 0o600); err != nil { // a file where the folder should be
		t.Fatal(err)
	}
	if err := s.Write(func(b *toll.Book) error { return b.PutVehicle(toll.Vehicle{Reg: "MH12AB1234", Class: "2 axle"}) }); err == nil {
		t.Fatal("want a save error")
	}
	s.Read(func(b *toll.Book) {
		if len(b.Vehicles) != 0 {
			t.Fatal("memory changed although the save failed")
		}
	})
}
