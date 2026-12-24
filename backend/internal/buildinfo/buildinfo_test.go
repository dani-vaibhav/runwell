package buildinfo

import "testing"

func TestModulePath(t *testing.T) {
	if Module != "github.com/dani-vaibhav/runwell" {
		t.Fatalf("module path = %q", Module)
	}
	if Name != "runwell" {
		t.Fatalf("name = %q", Name)
	}
}
