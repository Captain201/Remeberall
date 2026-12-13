// Version is the single source of the release number. Bump it BEFORE building so the label matches the git tag.
package main

const Version = "0.19.0"

// commit and built are stamped by the Dockerfile through -ldflags "-X main.commit=... -X main.built=...".
var (
	commit = "dev"
	built  = ""
)
