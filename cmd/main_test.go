package main

import (
	"reflect"
	"testing"
)

func TestSplitCSVTrimsAndDropsEmptyValues(t *testing.T) {
	got := splitCSV(" tasks, reflection ,, professor ")
	want := []string{"tasks", "reflection", "professor"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("splitCSV = %v, want %v", got, want)
	}
	if got := splitCSV("  "); len(got) != 0 {
		t.Fatalf("empty input returned %v", got)
	}
}
