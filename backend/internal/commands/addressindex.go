package commands

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"

	"openlitfass/backend/internal/addresses"
	"openlitfass/backend/internal/atomicfile"
	"openlitfass/backend/internal/cli"
)

// AddressIndex is the command address-index. It has no binary of its own:
// only the workflow that renders the map runs it.
func AddressIndex(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("address-index", flag.ContinueOnError)
	out := fs.String("out", "addresses.json", "`file` to write the index to")
	if done, code := cli.Parse(fs, "Makes the address index of an instance from OpenStreetMap data on standard input,\na sequence of GeoJSON features as written by osmium export -f geojsonseq.", "address-index [-out FILE] < FEATURES", args, stdout, stderr); done {
		return code
	}
	if fs.NArg() > 0 {
		fmt.Fprintln(stderr, "address-index reads standard input and takes no arguments")
		return cli.ExitUsage
	}
	if err := writeAddressIndex(*out, stdin, stdout); err != nil {
		fmt.Fprintf(stderr, "address-index: %v\n", err)
		return 1
	}
	return cli.ExitOK
}

func writeAddressIndex(path string, stdin io.Reader, stdout io.Writer) error {
	index, err := addresses.Build(stdin)
	if err != nil {
		return err
	}
	data, err := json.Marshal(index)
	if err != nil {
		return err
	}
	if err := atomicfile.WriteFile(path, append(data, '\n'), 0o644); err != nil {
		return err
	}
	streets, numbers := index.Count()
	fmt.Fprintf(stdout, "%d streets, %d house numbers\n", streets, numbers)
	return nil
}
