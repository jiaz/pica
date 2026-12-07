package main

import (
	"strings"
	"testing"
	"time"

	"github.com/jiaz/pica/internal/cardwatch"
)

func TestImportSaysADestinationIsNotConnected(t *testing.T) {
	runs := holdRuns(t)
	// A share that isn't mounted: nothing is written to it, since Import
	// stays off.
	share := "/Volumes/Pica Share " + strings.ReplaceAll(t.Name(), "/", "-")
	plans := recordPlans(t)
	app, f := startImport(t, photosStorage(t, share+"/Photos"))
	card := importCard(t, app)
	insertCard(t, app, f, card)
	app.ChooseMenu("File", "Import…")
	imp := importWindowOf(t, app)
	imp.WaitUntil(time.Second, func() bool { return plans.count() > 0 })

	imp.WaitFor("id:import-banner", time.Second)
	if got := textOf(imp, "id:import-banner-title"); got != "“"+share[len("/Volumes/"):]+"” is not connected" {
		t.Fatalf("the banner says %q", got)
	}
	if got := textOf(imp, "id:import-banner-hint"); got != "Connect it in Finder or choose another folder." {
		t.Fatalf("the banner's hint says %q", got)
	}
	if !imp.Find("id:import-start").Props.Disabled {
		t.Fatal("Import is on with the Photos folder's share not connected")
	}
	imp.Key("enter")
	imp.Settle()
	if runs.count() != 0 {
		t.Fatal("Enter imported to a share that isn't connected")
	}

	// The share mounted, the banner goes and the import is planned again.
	before := plans.count()
	f.set(card, cardwatch.Volume{Path: share, Name: share[len("/Volumes/"):], FSType: "smbfs"})
	imp.WaitUntil(time.Second, func() bool { return !imp.Exists("id:import-banner") })
	imp.WaitUntil(time.Second, func() bool { return plans.count() > before })
	imp.WaitUntil(time.Second, func() bool { return !imp.Find("id:import-start").Props.Disabled })
}

func TestImportSaysWhenThereIsNoRoom(t *testing.T) {
	runs := holdRuns(t)
	prev := importFreeBytes
	importFreeBytes = func(string) (int64, error) { return 1_000_000, nil }
	t.Cleanup(func() { importFreeBytes = prev })

	photos := newDir(t, "Photos")
	_, imp, _ := openPicking(t, photosStorage(t, photos))

	// The clip alone is 2.5 MB.
	imp.WaitFor("id:import-banner", time.Second)
	if got := textOf(imp, "id:import-banner-title"); !strings.HasPrefix(got, "2.5 MB ticked, ") || !strings.HasSuffix(got, ", "+importSize(1_000_000)+" free") {
		t.Fatalf("the banner says %q", got)
	}
	if got := textOf(imp, "id:import-banner-hint"); got != "Untick some or choose another folder." {
		t.Fatalf("the banner's hint says %q", got)
	}
	if !imp.Find("id:import-start").Props.Disabled {
		t.Fatal("Import is on with too little room")
	}
	imp.Key("enter")
	imp.Settle()
	if runs.count() != 0 {
		t.Fatal("Enter imported with too little room")
	}

	// The clip unticked, what is left fits.
	imp.Press("label:Import C0001.MP4")
	imp.WaitUntil(time.Second, func() bool { return !imp.Exists("id:import-banner") })
	if start := imp.Find("id:import-start"); start.Props.Disabled || allText(start) != "Import 5 Items" {
		t.Fatalf("Import with room: %q, disabled %v", allText(start), start.Props.Disabled)
	}
}
