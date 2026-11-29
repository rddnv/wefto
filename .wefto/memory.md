# Durable engineering memory

Use entries with a claim, classification (verified fact, assumption, or lesson), source, and review trigger. Link to the canonical requirement, decision, or test when one already owns the information.

- **Verified fact · bootstrap.** This checkout began on an unborn `main` branch with no tracked or untracked project files and no configured remote. Source: pre-bootstrap inspection with `git status --porcelain=v1 -b`, `git ls-files`, `ls -la`, and `git remote`. This is historical context for the initial checkpoint.

- **Lesson · macOS Go toolchain.** Go 1.24.3 here reports darwin/amd64. Its child invocation of Apple's Git launcher failed to load an x86_64 libxcrun from the arm64 developer tools. Source: Batch 01 `go build -v -x` diagnostics. Prepending `/Library/Developer/CommandLineTools/usr/bin` to PATH used the actual Git executable and allowed ordinary build, tests and vet with VCS stamping. Review when Go or Command Line Tools changes. This is a local environment workaround.

- **Lesson · storage qualification.** Batch 02 executed the storage tests on macOS arm64/APFS and in an isolated Linux arm64 guest with tmpfs. Those runs exercised process interruptions and competing writers. Windows cross-builds establish compilation. Native NTFS locking, replacement and recovery need their own evidence. Source and review trigger are in [workspace storage checks](../docs/verification.md#workspace-storage-checks) and [current state](state.json). Recheck on changes to platform file operations or the filesystems Wefto qualifies.

- **Lesson · native NTFS acceptance.** Windows handle metadata reads require attribute access. NTFS normalizes duplicate SYSTEM access entries, and a rename against a file held open without delete sharing can return access denied. The native acceptance suite confirmed the resulting fixes on both Windows architectures. Run linked-path tests with a token that can create symlinks. See the CI evidence in [current state](state.json) and recheck when the Windows storage primitives change.
