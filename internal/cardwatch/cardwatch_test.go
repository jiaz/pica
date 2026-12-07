package cardwatch

import "testing"

func TestIsCard(t *testing.T) {
	for _, tc := range []struct {
		fs          string
		local, dcim bool
		want        bool
		whatItHolds string
	}{
		{"exfat", true, true, true, "an exFAT card with DCIM"},
		{"msdos", true, true, true, "a FAT card with DCIM"},
		{"ExFAT", true, true, true, "a file system named in capitals"},
		{"exfat", true, false, false, "an exFAT stick without DCIM"},
		{"apfs", true, true, false, "an APFS disk with DCIM"},
		{"exfat", false, true, false, "an exFAT share with DCIM"},
		{"smbfs", false, true, false, "an SMB share with DCIM"},
	} {
		if got := IsCard(tc.fs, tc.local, tc.dcim); got != tc.want {
			t.Errorf("IsCard(%s) = %v, want %v", tc.whatItHolds, got, tc.want)
		}
	}
}

func TestVolumeOn(t *testing.T) {
	v := Volume{Path: "/Volumes/UNTITLED"}
	for path, want := range map[string]bool{
		"/Volumes/UNTITLED":                        true,
		"/Volumes/UNTITLED/":                       true,
		"/Volumes/UNTITLED/DCIM/100MSDCF":          true,
		"/Volumes/UNTITLED 1/DCIM":                 false,
		"/Volumes/UNTITLEDX":                       false,
		"/Users/someone/Pictures/Volumes/UNTITLED": false,
		"": false,
	} {
		if got := v.On(path); got != want {
			t.Errorf("On(%q) = %v, want %v", path, got, want)
		}
	}
	if (Volume{}).On("/Volumes") {
		t.Error("a volume with no path holds nothing")
	}
}
