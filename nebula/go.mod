module nebula

go 1.27

require (
	github.com/spf13/cobra v1.10.2
	orbit v0.0.0
	vault v0.0.0
)

replace (
	orbit => ../orbit
	vault => ../vault
)
