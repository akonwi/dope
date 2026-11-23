module github.com/akonwi/still/cmd/still

go 1.27.0

require (
	github.com/akonwi/ard v0.0.0
	github.com/akonwi/still v0.0.0
	github.com/pelletier/go-toml/v2 v2.2.4
)

require (
	golang.org/x/mod v0.41.0 // indirect
	golang.org/x/sync v0.23.0 // indirect
	golang.org/x/text v0.33.0 // indirect
	golang.org/x/tools v0.51.0 // indirect
)

replace github.com/akonwi/ard => ../../../ard/compiler

replace github.com/akonwi/still => ../..
