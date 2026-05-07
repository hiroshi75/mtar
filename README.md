# mtar

`mtar` bundles the files in a directory into one plain text document for Large Language Models.

It is a small `tar`-like command for code and document context: point it at a project, choose what to include or exclude, and get a single LLM-friendly text file that preserves the directory structure and file contents.

## Why mtar?

LLMs work best when the context you give them is explicit and structured. Copying files by hand is slow, error-prone, and often loses the shape of the project. `mtar` creates a readable text bundle with:

- archive metadata
- a directory tree
- each file's relative path, size, mode, and content
- include and exclude filters for keeping context focused
- sensible defaults for skipping hidden paths and binary files

Use it to prepare source code, docs, agent instructions, prompts, configuration snippets, or any other project files you want to hand to an LLM.

## Install

Download a binary from the GitHub Releases page, or build from source:

```sh
go install github.com/hiroshi75/mtar@latest
```

`go install` writes the binary to `$(go env GOPATH)/bin`. On macOS and Linux this is usually `~/go/bin/mtar`, so make sure that directory is on your `PATH`.

For zsh on macOS:

```sh
echo 'export PATH="$PATH:$(go env GOPATH)/bin"' >> ~/.zshrc
source ~/.zshrc
```

For bash:

```sh
echo 'export PATH="$PATH:$(go env GOPATH)/bin"' >> ~/.bashrc
source ~/.bashrc
```

Check that `mtar` is available:

```sh
mtar --version
```

Local build:

```sh
go build -o mtar .
```

## Usage

```sh
mtar [options] <directory>
```

Write a full project bundle:

```sh
mtar -o context.txt .
```

Include only Python and Markdown files:

```sh
mtar -o context.txt --include '*.py,*.md' .
```

Bundle agent instructions for an LLM:

```sh
mtar -o context.txt --include 'AGENTS.md,.agents/*' .
```

Copy the bundle directly to the clipboard on macOS or Windows:

```sh
mtar --clipboard --include '*.go,*.md' .
```

Write a file and also copy the same bundle to the clipboard:

```sh
mtar -o context.txt --clip .
```

Exclude generated or noisy files:

```sh
mtar -o context.txt --exclude '.git' --exclude 'dist/**' --exclude '*.png' .
```

Include hidden files and directories:

```sh
mtar -o context.txt --hidden --exclude '.git' .
```

## Options

| Option | Description |
| --- | --- |
| `-o`, `--output` | Write output to a file instead of stdout. |
| `--clipboard`, `--clip` | Copy output to the clipboard. Supported on macOS and Windows. |
| `--include` | Include glob pattern. Repeatable or comma-separated. |
| `--exclude` | Exclude glob pattern. Repeatable or comma-separated. |
| `--hidden` | Include hidden files and directories. |
| `--binary` | Include binary files. |
| `--version` | Print version. |

Patterns are matched against both slash-separated relative paths and basenames.

Examples:

- `*.go` matches Go files by basename.
- `src/**/*.go` matches Go files below `src`.
- `dist/**` excludes everything below `dist`.
- `.agents/*` includes files below `.agents` recursively.

Hidden files and directories are skipped by default, but an explicit include pattern such as `.agents/*` includes that hidden path.

## Output Format

The generated text is intentionally plain and readable:

````text
# mtar archive

Generated: 2026-05-08T07:35:44+09:00
Root: /path/to/project
Files: 2

## Directory tree

```text
.
  README.md
  src/
    main.go
```

## File contents

### README.md

```text
--- path: README.md
--- size: 1234 bytes
--- mode: -rw-r--r--
---
...
```
````

## Release Builds

Release artifacts are provided for:

- macOS Apple Silicon: `mtar-darwin-arm64`
- macOS Intel: `mtar-darwin-amd64`
- Linux x86_64: `mtar-linux-amd64`
- Windows x86_64: `mtar-windows-amd64.exe`

## Development

Run tests:

```sh
go test ./...
```

Build release binaries:

```sh
GOOS=darwin GOARCH=arm64 go build -trimpath -ldflags='-s -w' -o dist/mtar-darwin-arm64 .
GOOS=darwin GOARCH=amd64 go build -trimpath -ldflags='-s -w' -o dist/mtar-darwin-amd64 .
GOOS=linux GOARCH=amd64 go build -trimpath -ldflags='-s -w' -o dist/mtar-linux-amd64 .
GOOS=windows GOARCH=amd64 go build -trimpath -ldflags='-s -w' -o dist/mtar-windows-amd64.exe .
```
