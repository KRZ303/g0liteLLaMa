//go:build !webassets

package webassets

import "io/fs"

func Assets() fs.FS { return nil }
