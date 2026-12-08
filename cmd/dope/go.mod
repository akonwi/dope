module github.com/akonwi/dope/cmd/dope

go 1.27.0

require (
	github.com/akonwi/ard/compiler v0.49.1
	github.com/akonwi/dope v0.0.0
	github.com/pelletier/go-toml/v2 v2.2.4
	golang.org/x/net v0.59.0
)

require (
	golang.org/x/mod v0.41.0 // indirect
	golang.org/x/sync v0.23.0 // indirect
	golang.org/x/text v0.42.0 // indirect
	golang.org/x/tools v0.51.0 // indirect
)

replace github.com/akonwi/dope => ../..
