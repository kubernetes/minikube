# Development tool installer

From the repository root, run `make tools` to install the pinned development
tools into `out/tools/bin`, or `make tools-check` to check those installations.
The Go commands accept optional tool names to operate on a subset.
If your environment has Go but not Make, use:

```sh
go run -C hack ./tools install
go run -C hack ./tools check
```

The installer downloads only pinned release archives, checks the SHA-256 digest in
`hack/tools.yaml`, and extracts only the named executable. No separate archive
utilities are needed.

The first tool is Sonobuoy, used by the conformance script. It is available on
Linux/macOS (amd64 and arm64) and Windows (amd64). To bump it, update its version
together with its platform URLs and digests. Each tool in the manifest defines
its version command arguments and the exact executable member in each tar.gz
release asset; no Go code edits are needed to add a tool that follows this format.
