package runtimeinstaller

import (
	"context"
	"fmt"
	"io"
	"net/url"
	"path"
	"time"
)

// InstallProgress describes the current operation. A percentage applies to
// the named archive. The task reports 100 after the installation succeeds.
type InstallProgress struct {
	Percent       float64
	Indeterminate bool
	Message       string
}

func reportInstallPhase(report func(InstallProgress), message string) {
	if report != nil {
		report(InstallProgress{Indeterminate: true, Message: message})
	}
}

func archiveName(archive Archive) string {
	parsed, err := url.Parse(archive.URL)
	if err != nil {
		return "archive"
	}
	return path.Base(parsed.Path)
}

// archiveProgress implements io.Writer so reporting follows successful writes
// to both the archive and its checksum. Report the first write without delay.
type archiveProgress struct {
	name   string
	bytes  int64
	total  int64
	last   time.Time
	report func(InstallProgress)
}

func (progress *archiveProgress) Write(data []byte) (int, error) {
	progress.bytes += int64(len(data))
	now := time.Now()
	if now.Sub(progress.last) < time.Second {
		return len(data), nil
	}
	progress.last = now
	message := fmt.Sprintf("Downloading %s · %s", progress.name, archiveSize(progress.bytes))
	if progress.total > 0 {
		message += " / " + archiveSize(progress.total)
		progress.report(InstallProgress{Percent: min(99, float64(progress.bytes)*100/float64(progress.total)), Message: message})
	} else {
		reportInstallPhase(progress.report, message)
	}
	return len(data), nil
}

func archiveSize(bytes int64) string {
	const mebibyte = 1 << 20
	if bytes >= mebibyte {
		return fmt.Sprintf("%.1f MiB", float64(bytes)/mebibyte)
	}
	if bytes >= 1024 {
		return fmt.Sprintf("%.1f KiB", float64(bytes)/1024)
	}
	return fmt.Sprintf("%d bytes", bytes)
}

type cancelableReader struct {
	ctx context.Context
	in  io.Reader
}

func (reader cancelableReader) Read(buffer []byte) (int, error) {
	if err := reader.ctx.Err(); err != nil {
		return 0, err
	}
	return reader.in.Read(buffer)
}
