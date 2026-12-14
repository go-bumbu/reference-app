// A module boundary, not a Go module anyone builds: it keeps webui/ out of the ./... of the main module. npm packages
// can ship Go sources (flatted, a dependency of ESLint, has webui/node_modules/flatted/golang/), which go test,
// golangci-lint and the coverage gate would otherwise build, lint and count as part of reference-app.
module github.com/go-bumbu/reference-app/webui

go 1.26.0
