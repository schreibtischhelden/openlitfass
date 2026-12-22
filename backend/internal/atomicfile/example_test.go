package atomicfile_test

import (
	"fmt"
	"os"
	"path/filepath"

	"openlitfass/backend/internal/atomicfile"
)

func ExampleWriteFile() {
	dir, _ := os.MkdirTemp("", "atomicfile")
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "events.json")

	if err := atomicfile.WriteFile(path, []byte(`[]`), 0o644); err != nil {
		fmt.Println(err)
		return
	}
	data, _ := os.ReadFile(path)
	fmt.Println(string(data))
	// Output: []
}
