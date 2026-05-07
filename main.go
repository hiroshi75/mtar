package main

import (
	"bufio"
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"
)

const version = "0.1.1"

type patternList []string

func (p *patternList) String() string {
	return strings.Join(*p, ",")
}

func (p *patternList) Set(value string) error {
	for _, item := range strings.Split(value, ",") {
		item = strings.TrimSpace(item)
		if item != "" {
			*p = append(*p, filepath.ToSlash(item))
		}
	}
	return nil
}

type options struct {
	output        string
	outputAbs     string
	clipboard     bool
	includes      patternList
	excludes      patternList
	includeHidden bool
	includeBinary bool
}

type entry struct {
	relPath string
	size    int64
	mode    fs.FileMode
}

func main() {
	if err := run(os.Args[1:], os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "mtar:", err)
		os.Exit(1)
	}
}

var copyToClipboard = copyToClipboardSystem

func run(args []string, stdout io.Writer, stderr io.Writer) error {
	var opts options

	flags := flag.NewFlagSet("mtar", flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.StringVar(&opts.output, "o", "", "write output to file instead of stdout")
	flags.StringVar(&opts.output, "output", "", "write output to file instead of stdout")
	flags.BoolVar(&opts.clipboard, "clipboard", false, "copy output to the clipboard")
	flags.BoolVar(&opts.clipboard, "clip", false, "copy output to the clipboard")
	flags.Var(&opts.includes, "include", "include file glob pattern; repeatable or comma-separated")
	flags.Var(&opts.excludes, "exclude", "exclude file or directory glob pattern; repeatable or comma-separated")
	flags.BoolVar(&opts.includeHidden, "hidden", false, "include hidden files and directories")
	flags.BoolVar(&opts.includeBinary, "binary", false, "include binary files")

	showVersion := flags.Bool("version", false, "print version")
	showHelp := flags.Bool("help", false, "print help")

	flags.Usage = func() {
		fmt.Fprintln(flags.Output(), "Usage: mtar [options] <directory>")
		fmt.Fprintln(flags.Output())
		fmt.Fprintln(flags.Output(), "Concatenate files under a directory into one LLM-friendly plain text document.")
		fmt.Fprintln(flags.Output())
		fmt.Fprintln(flags.Output(), "Options:")
		flags.PrintDefaults()
	}

	if err := flags.Parse(args); err != nil {
		return err
	}
	if *showHelp {
		flags.Usage()
		return nil
	}
	if *showVersion {
		fmt.Fprintln(stdout, version)
		return nil
	}

	if flags.NArg() != 1 {
		flags.Usage()
		return errors.New("exactly one directory is required")
	}

	root, err := filepath.Abs(flags.Arg(0))
	if err != nil {
		return err
	}
	info, err := os.Stat(root)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("%s is not a directory", flags.Arg(0))
	}
	if opts.output != "" {
		opts.outputAbs, err = filepath.Abs(opts.output)
		if err != nil {
			return err
		}
	}

	entries, skipped, err := collectEntries(root, opts)
	if err != nil {
		return err
	}

	var out io.Writer = stdout
	var file *os.File
	if opts.output != "" {
		file, err = os.Create(opts.output)
		if err != nil {
			return err
		}
		defer file.Close()
		out = file
	}

	if opts.clipboard {
		var buffer bytes.Buffer
		if err := writeArchive(&buffer, root, entries, skipped, opts); err != nil {
			return err
		}
		if opts.output != "" {
			if _, err := out.Write(buffer.Bytes()); err != nil {
				return err
			}
		}
		if err := copyToClipboard(buffer.Bytes()); err != nil {
			return err
		}
		fmt.Fprintln(stderr, "Copied archive to clipboard.")
		return nil
	}

	writer := bufio.NewWriter(out)
	if err := writeArchive(writer, root, entries, skipped, opts); err != nil {
		return err
	}
	return writer.Flush()
}

func copyToClipboardSystem(content []byte) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("pbcopy")
	case "windows":
		cmd = exec.Command("clip")
	default:
		return fmt.Errorf("clipboard output is not supported on %s", runtime.GOOS)
	}

	stdin, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	if _, err := stdin.Write(content); err != nil {
		_ = stdin.Close()
		_ = cmd.Wait()
		return err
	}
	if err := stdin.Close(); err != nil {
		_ = cmd.Wait()
		return err
	}
	return cmd.Wait()
}

func collectEntries(root string, opts options) ([]entry, []string, error) {
	var entries []entry
	var skipped []string

	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if path == root {
			return nil
		}

		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if opts.outputAbs != "" && samePath(path, opts.outputAbs) {
			return nil
		}
		name := d.Name()

		if !opts.includeHidden && strings.HasPrefix(name, ".") {
			includedHidden := len(opts.includes) > 0 && matchesAny(opts.includes, rel, name)
			if d.IsDir() {
				if !includedHidden && !patternsMayMatchDescendant(opts.includes, rel) {
					return filepath.SkipDir
				}
			} else if !includedHidden {
				return nil
			}
		}

		if matchesAny(opts.excludes, rel, name) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}

		if d.IsDir() {
			return nil
		}

		if len(opts.includes) > 0 && !matchesAny(opts.includes, rel, name) {
			return nil
		}

		info, err := d.Info()
		if err != nil {
			return err
		}
		if !opts.includeBinary {
			binary, err := isBinaryFile(path)
			if err != nil {
				return err
			}
			if binary {
				skipped = append(skipped, rel+" (binary)")
				return nil
			}
		}

		entries = append(entries, entry{
			relPath: rel,
			size:    info.Size(),
			mode:    info.Mode(),
		})
		return nil
	})
	if err != nil {
		return nil, nil, err
	}

	sort.Slice(entries, func(i, j int) bool {
		return entries[i].relPath < entries[j].relPath
	})
	sort.Strings(skipped)

	return entries, skipped, nil
}

func samePath(a string, b string) bool {
	absA, errA := filepath.Abs(a)
	absB, errB := filepath.Abs(b)
	if errA != nil || errB != nil {
		return a == b
	}
	return absA == absB
}

func matchesAny(patterns []string, relPath string, base string) bool {
	for _, pattern := range patterns {
		if matchesPattern(pattern, relPath, base) {
			return true
		}
	}
	return false
}

func matchesPattern(pattern string, relPath string, base string) bool {
	pattern = filepath.ToSlash(pattern)
	if strings.HasSuffix(pattern, "/*") {
		prefix := strings.TrimSuffix(pattern, "/*") + "/"
		if strings.HasPrefix(relPath, prefix) {
			return true
		}
	}

	if ok, _ := filepath.Match(pattern, relPath); ok {
		return true
	}
	if ok, _ := filepath.Match(pattern, base); ok {
		return true
	}
	if strings.Contains(pattern, "/") {
		return pathSegmentsMatch(pattern, relPath)
	}
	return false
}

func patternsMayMatchDescendant(patterns []string, dir string) bool {
	for _, pattern := range patterns {
		pattern = filepath.ToSlash(pattern)
		if pattern == dir || strings.HasPrefix(pattern, dir+"/") {
			return true
		}
	}
	return false
}

func pathSegmentsMatch(pattern string, relPath string) bool {
	patternParts := strings.Split(pattern, "/")
	pathParts := strings.Split(relPath, "/")
	return matchParts(patternParts, pathParts)
}

func matchParts(patternParts []string, pathParts []string) bool {
	if len(patternParts) == 0 {
		return len(pathParts) == 0
	}
	if patternParts[0] == "**" {
		for i := 0; i <= len(pathParts); i++ {
			if matchParts(patternParts[1:], pathParts[i:]) {
				return true
			}
		}
		return false
	}
	if len(pathParts) == 0 {
		return false
	}
	ok, err := filepath.Match(patternParts[0], pathParts[0])
	if err != nil || !ok {
		return false
	}
	return matchParts(patternParts[1:], pathParts[1:])
}

func isBinaryFile(path string) (bool, error) {
	file, err := os.Open(path)
	if err != nil {
		return false, err
	}
	defer file.Close()

	buf := make([]byte, 8192)
	n, err := file.Read(buf)
	if err != nil && err != io.EOF {
		return false, err
	}
	if n == 0 {
		return false, nil
	}
	buf = buf[:n]
	if bytes.IndexByte(buf, 0) >= 0 {
		return true, nil
	}
	controlCount := 0
	for _, b := range buf {
		if b < 0x20 && b != '\n' && b != '\r' && b != '\t' && b != '\f' {
			controlCount++
		}
	}
	return controlCount > len(buf)/3, nil
}

func writeArchive(writer io.Writer, root string, entries []entry, skipped []string, opts options) error {
	fmt.Fprintln(writer, "# mtar archive")
	fmt.Fprintln(writer)
	fmt.Fprintf(writer, "Generated: %s\n", time.Now().Format(time.RFC3339))
	fmt.Fprintf(writer, "Root: %s\n", root)
	fmt.Fprintf(writer, "Files: %d\n", len(entries))
	if len(opts.includes) > 0 {
		fmt.Fprintf(writer, "Include patterns: %s\n", strings.Join(opts.includes, ", "))
	}
	if len(opts.excludes) > 0 {
		fmt.Fprintf(writer, "Exclude patterns: %s\n", strings.Join(opts.excludes, ", "))
	}
	if len(skipped) > 0 {
		fmt.Fprintf(writer, "Skipped: %d\n", len(skipped))
	}
	fmt.Fprintln(writer)

	fmt.Fprintln(writer, "## Directory tree")
	fmt.Fprintln(writer)
	fmt.Fprintln(writer, "```text")
	writeTree(writer, entries)
	fmt.Fprintln(writer, "```")
	fmt.Fprintln(writer)

	if len(skipped) > 0 {
		fmt.Fprintln(writer, "## Skipped files")
		fmt.Fprintln(writer)
		for _, rel := range skipped {
			fmt.Fprintf(writer, "- %s\n", rel)
		}
		fmt.Fprintln(writer)
	}

	fmt.Fprintln(writer, "## File contents")
	for _, entry := range entries {
		if err := writeFile(writer, root, entry); err != nil {
			return err
		}
	}
	return nil
}

func writeTree(writer io.Writer, entries []entry) {
	if len(entries) == 0 {
		fmt.Fprintln(writer, ".")
		return
	}

	dirs := map[string]bool{".": true}
	files := map[string]entry{}
	for _, entry := range entries {
		files[entry.relPath] = entry
		dir := filepath.ToSlash(filepath.Dir(entry.relPath))
		for dir != "." && dir != "" {
			dirs[dir] = true
			dir = filepath.ToSlash(filepath.Dir(dir))
		}
	}

	var lines []string
	for dir := range dirs {
		if dir != "." {
			lines = append(lines, dir+"/")
		}
	}
	for path := range files {
		lines = append(lines, path)
	}
	sort.Strings(lines)

	fmt.Fprintln(writer, ".")
	for _, line := range lines {
		trimmed := strings.TrimSuffix(line, "/")
		depth := strings.Count(trimmed, "/") + 1
		name := filepath.Base(trimmed)
		if strings.HasSuffix(line, "/") {
			name += "/"
		}
		fmt.Fprintf(writer, "%s%s\n", strings.Repeat("  ", depth), name)
	}
}

func writeFile(writer io.Writer, root string, entry entry) error {
	path := filepath.Join(root, filepath.FromSlash(entry.relPath))
	content, err := os.ReadFile(path)
	if err != nil {
		return err
	}

	fmt.Fprintln(writer)
	fmt.Fprintf(writer, "### %s\n", entry.relPath)
	fmt.Fprintln(writer)
	fmt.Fprintln(writer, "```text")
	fmt.Fprintf(writer, "--- path: %s\n", entry.relPath)
	fmt.Fprintf(writer, "--- size: %d bytes\n", entry.size)
	fmt.Fprintf(writer, "--- mode: %s\n", entry.mode.String())
	fmt.Fprintln(writer, "---")
	if len(content) > 0 {
		if _, err := writer.Write(content); err != nil {
			return err
		}
		if content[len(content)-1] != '\n' {
			fmt.Fprintln(writer)
		}
	}
	fmt.Fprintln(writer, "```")
	return nil
}
