//go:build !darwin && !windows

package app

import "testing"

func TestFileURIEscapesSpecialPathCharacters(t *testing.T) {
	got := fileURI("/home/jaylen/My Project/报告 #1.txt")
	want := "file:///home/jaylen/My%20Project/%E6%8A%A5%E5%91%8A%20%231.txt"
	if got != want {
		t.Fatalf("fileURI() = %q, want %q", got, want)
	}
}
