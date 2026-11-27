// Command generate copies the API schema from the pinned gotd dependency.
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
)

func main() {
	out, err := exec.Command("go", "list", "-m", "-json", "github.com/gotd/td").Output()
	check(err)
	var mod struct{ Dir, Version string }
	check(json.Unmarshal(out, &mod))
	data, err := os.ReadFile(filepath.Join(mod.Dir, "_schema", "telegram.tl"))
	check(err)
	check(os.WriteFile("schema.tl", data, 0644))
	fmt.Println("Copied Telegram schema from gotd", mod.Version)
}
func check(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
