package exporter

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"rommeta/internal/dat"
)

func TestImportedDiscSetBindsCompletePackagesOnly(t *testing.T) {
	options, _, _ := fixture(t)
	const platform = "3DO Interactive Multiplayer"
	const first = "Nebula (USA) (Disc 1)"
	const second = "Nebula (USA) (Disc 2)"
	const third = "Nebula (USA) (Disc 3)"
	const other = "Nebula (Europe) (Disc 3)"
	const a = "Compass (France) (Disc A)"
	const b = "Compass (France) (Disc B)"
	var xml strings.Builder
	xml.WriteString("<datafile><header><name>" + platform + "</name><author>Redump</author></header>")
	for _, name := range []string{first, second, third, other, a, b} {
		fmt.Fprintf(&xml, "<game name=%q><rom name='track.bin' size='1' crc='12345678'/></game>", name)
	}
	xml.WriteString("</datafile>")
	path := filepath.Join(t.TempDir(), "optical.dat")
	put(t, path, []byte(xml.String()))
	result, err := dat.Import(path, dat.ImportOptions{DataRoot: options.DataRoot, Apply: true})
	if err != nil || result.DiscSets.Added != 2 || result.DiscSets.Held != 1 {
		t.Fatalf("%+v %v", result, err)
	}
	for _, test := range []struct {
		dir                string
		names              []string
		catalogOnly, match bool
	}{
		{"Complete", []string{first, second, third}, false, true},
		{"Partial", []string{first, second}, false, false},
		{"Mixed", []string{first, second, other}, true, false},
		{"Lettered", []string{a, b}, true, true},
	} {
		t.Run(test.dir, func(t *testing.T) {
			for _, name := range test.names {
				put(t, filepath.Join(options.ROMRoot, test.dir, name+".chd"), syntheticCHD())
			}
			var obs ObservedInput
			var err error
			if test.catalogOnly {
				obs, err = ObserveCatalogInput(options.ROMRoot, test.dir)
			} else {
				obs, err = ObserveInput(options.ROMRoot, "3do", test.dir)
			}
			if err != nil {
				t.Fatal(err)
			}
			catalog, err := NewLookupCatalog(options.DataRoot, "")
			if err != nil {
				t.Fatal(err)
			}
			resolver, err := catalog.Open(platform)
			if err != nil {
				t.Fatal(err)
			}
			plan, err := resolver.ResolveBindings([]ObservedInput{obs}, true)
			if err != nil {
				t.Fatal(err)
			}
			r := plan.Records[0]
			if (r.Status == "matched") != test.match || test.match && (!strings.Contains(r.Reason, "declared disc set") || r.Release != "" || r.SHA1 != "") {
				t.Fatalf("incorrect package binding: %+v", r)
			}
		})
	}
}
