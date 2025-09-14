package internal

import "testing"

func TestGetPhysicalInterfaceNames(t *testing.T) {
	names, err := getPhysicalInterfaceNames()
	if err != nil {
		t.Errorf("Failed to get physical interface names, caused by: %s", err)
	}
	t.Logf("physical interface names: %v", names)
}
