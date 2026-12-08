// Command refapp is the reference app: an HTTP server with a web UI and a JSON API, and the CLI that runs it.
package main

import (
	"github.com/go-bumbu/reference-app/app/cmd"
)

func main() {
	cmd.Execute()
}
