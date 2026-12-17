package sshkeys

import (
	"testing"
	"time"
)

func TestListReportsCreationDate(t *testing.T) {
	dir := t.TempDir()
	before := time.Now().Add(-time.Minute)
	if _, err := Generate(dir, "id_test", "", nil); err != nil {
		t.Fatal(err)
	}
	keys, err := List(dir)
	if err != nil || len(keys) != 1 {
		t.Fatalf("List: %v %+v", err, keys)
	}
	if c := keys[0].Created; c.Before(before) || c.After(time.Now().Add(time.Minute)) {
		t.Fatalf("data di creazione inattesa: %v", c)
	}
}
