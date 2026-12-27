# Private workspace transfer

The controller keeps a private filesystem mirror for the existing file, sync and artifact APIs. The Kubernetes provider calls `Push` before execution and `Pull` after the guest has reaped every descendant. Each operation has a fresh, independently verified attachment. The provider must hold its exclusive claim and validate the namespace, Pod UID, volume, generation and owner outside this package.

The guest reads its Pod UID from `BOXMYAGENT_POD_UID` at startup and returns it with the owner and session challenge on health. This variable is absent from the default command environment. PID 1 prevents reopening its control descriptors. Commands use separate pipes or a PTY. A probe while executing returns busy. No new command can run in a Pod until an initial import succeeds.

## Sender and receiver

1. On the approved management stream, send the operation, either `import` or `export`. The caller supplies adapters for a single complete JSON line per frame. The transport owns newlines and cancellation of blocked reads or writes.
2. The sender lists eligible regular files and computes the standard workspace manifest. The receiver establishes its own current baseline and requests only differing file contents. Changes in executable bits use metadata alone.
3. The sender rejects repeated and unselected paths. Both sides check the session, operation, byte offsets, limits, SHA-256 digests and expected file sizes. A damaged, incomplete or stale stream cannot commit a partial transfer.
4. The receiver uses the ordinary journaled sync transaction to apply the authoritative file tree. Both sides must confirm the final manifest digest. The controller calls `Recover` to resolve interrupted host publication before opening the next transfer. Its journal is a private sibling of the mirror. Guest staging uses temporary storage and the guest blocks command admission after an incomplete import.

A lost confirmation does not prove the write failed. Never invoke the command again to repair a missing response. Keep the workspace quarantined if the provider cannot recover the dirty mirror or prove the previous writer stopped. Discarding a Pod does not by itself prove that storage has detached.

## Limits

One frame carries up to 32 KiB of decoded payload. A manifest or path request is limited to 16 MiB. A file and the combined transferred delta each have a 32 MiB limit. The underlying workspace limit is 100,000 paths and 64 MiB of rollback data. The implementation transfers file contents and normalized executable bits. Empty directories, hard links, symlinks and special entries have no transfer representation. Standard credential exclusions apply. An unsafe destination or unsupported file fails closed. Protect the controller's private parent directory and provision space for file staging, recovery and guest scratch.

## Verification

From the module root on a non-root Linux host with Go 1.25+, unprivileged user and network namespaces, bubblewrap and a merged /usr layout, run the following. The rootless guest test starts the compiled image entrypoint as PID 1. It does not connect to a Kubernetes cluster.

```sh
go test -race -count=3 ./internal/bridge
go vet ./internal/bridge ./internal/runtime
BOXMYAGENT_BRIDGE_SCALE=1 go test -v -count=1 -run '^TestTransfer10000$' ./internal/bridge
CGO_ENABLED=0 go build -o bin/guest-bridge ./cmd/guest
BOXMYAGENT_BRIDGE_GUEST="$PWD/bin/guest-bridge" go test -count=1 -v \
  -run '^TestGuest(BridgeLinux|ReconnectTransfer|RejectBeforeMirror)$' ./internal/runtime
python3 -B images/check-guest.py "$PWD/bin/guest-bridge"
```

On a Linux arm64 development VM, the message-pipe trial used two preseeded 10,000-file trees. One content change transferred five file bytes in 1.357 seconds. A subsequent mode-only change transferred zero file bytes in 1.368 seconds. The durations include manifest processing and application and exclude the Kubernetes network. The real namespace test pushed 96,000 bytes across multiple frames, ran a shell, recovered the report and executable bit, and reattached. Identity, descriptor isolation, stdout containing fake control messages, stale sessions, interrupted imports and corrupted chunks were also tested. The original guest check and Docker Engine simulation passed. Qualify Kubernetes admission, attachment, isolation and fencing separately on the target nodes.
