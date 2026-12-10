package main

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"os/exec"
	"strconv"
	"strings"
	"unicode/utf8"
)

const governedFileMode = "100644"

type treeBlob struct{ name, oid string }

// Git's batch protocol sends a header, exactly size bytes of raw content,
// and one terminating newline. The content itself may contain any bytes.
func readBatchBlob(r *bufio.Reader, oid string) ([]byte, error) {
	header, err := r.ReadSlice('\n')
	if err != nil {
		return nil, fmt.Errorf("read header for %s: %w", oid, err)
	}
	fields := strings.Fields(string(header))
	if len(fields) != 3 || fields[0] != oid || fields[1] != "blob" {
		return nil, fmt.Errorf("unexpected cat-file response for %s: %q", oid, bytes.TrimSpace(header))
	}
	size, err := strconv.ParseInt(fields[2], 10, 64)
	if err != nil || size < 0 {
		return nil, fmt.Errorf("invalid size %q for blob %s", fields[2], oid)
	}
	data, err := io.ReadAll(io.LimitReader(r, size))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) != size {
		return nil, fmt.Errorf("truncated blob %s: %w", oid, io.ErrUnexpectedEOF)
	}
	end, err := r.ReadByte()
	if err != nil {
		return nil, fmt.Errorf("read terminator for %s: %w", oid, err)
	}
	if end != '\n' {
		return nil, fmt.Errorf("invalid terminator for blob %s", oid)
	}
	return data, nil
}

func forEachSnapshotBlob(tree string, visit func(treeBlob, []byte) error) (err error) {
	entries, err := git("ls-tree", "--full-tree", "-r", "-z", tree, "--", ".design")
	if err != nil {
		return err
	}
	var blobs []treeBlob
	var requests strings.Builder
	for _, entry := range strings.Split(strings.TrimSuffix(string(entries), "\x00"), "\x00") {
		meta, name, ok := strings.Cut(entry, "\t")
		fields := strings.Fields(meta)
		if !ok || len(fields) != 3 || fields[0] != governedFileMode || fields[1] != "blob" || !utf8.ValidString(name) {
			return fmt.Errorf("invalid governed tree entry %q", entry)
		}
		blobs = append(blobs, treeBlob{name, fields[2]})
		requests.WriteString(fields[2])
		requests.WriteByte('\n')
	}
	cmd := exec.Command("git", "--no-replace-objects", "cat-file", "--batch", "--buffer")
	cmd.Stdin = strings.NewReader(requests.String())
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	defer func() {
		// A rejected record can leave Git writing a later blob. Close the reader
		// before waiting, so neither the producer nor the stdin pump gets stuck.
		pipe.Close()
		if waitErr := cmd.Wait(); waitErr != nil {
			if err == nil {
				err = fmt.Errorf("git cat-file: %w: %s", waitErr, strings.TrimSpace(stderr.String()))
			} else if msg := strings.TrimSpace(stderr.String()); msg != "" {
				err = fmt.Errorf("%w (git cat-file: %s)", err, msg)
			}
		}
	}()
	reader := bufio.NewReader(pipe)
	for _, blob := range blobs {
		data, err := readBatchBlob(reader, blob.oid)
		if err != nil {
			return fmt.Errorf("%s: %w", blob.name, err)
		}
		if err := visit(blob, data); err != nil {
			return err
		}
	}
	return nil
}
