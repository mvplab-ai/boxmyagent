# Why the system works this way

These are design notes for maintainers. Each decision explains a behavior you can observe, the cost it imposes and a check to run before changing it. They describe the current single-host implementation.

## One controller owns the data directory

**Problem.** Two services can each remember a different owner for the same workspace. Each could independently decide that a replacement has permission to write.

**Decision.** The controller acquires an exclusive data-directory lock and opens SQLite with one database connection. It records project state, operation receipts and retry information. The runtime is responsible for actions that SQL cannot perform, such as stopping a guest.

**Consequence.** Run a replacement controller only after the old writer has stopped. A filesystem that cannot enforce the required locking or rename semantics is unsuitable. The operator has one point of recovery and one point of contention. A slow operation under the controller lock can delay other requests.

**Before changing this.** Test a second writer, loss of the first writer during a mutation, an old completion arriving late, the retained retry identity and cleanup. Measure a list request while another sandbox is starting. Raw throughput alone cannot demonstrate safe ownership. Read [persistence](persistence.md) and the [operator guide](operations.md).

## A checkout crosses an explicit file boundary

**Problem.** A local working tree can contain uncommitted changes, a large dependency cache, credentials and reports from the previous attempt. A sandbox may also contain files the developer has never downloaded.

**Decision.** The client selects files and supplies a manifest. The service can plan the difference, check the run's input identity and commit the selected changes under the current owner. Pulling files back has a separate review and apply path.

**Consequence.** The upload can take longer than a direct bind mount. In exchange, an operator can inspect the selection before transfer and distinguish the submitted input from a later checkout. A local edit after a preview can invalidate the planned transfer. The client still cannot identify every sensitive value in an ordinary source file.

**Before changing this.** Exercise excluded paths, a tree change during upload, a file changed by the guest and a conflicting local edit. Check file modes, sizes, content and cleanup of staging files. The [file guide](files-and-artifacts.md) explains why a deletion requires separate authority.

## An accepted request can have an unknown outcome

**Problem.** A guest can write an external record and then lose contact before its exit reaches the controller. A missing reply is consistent with both a completed write and an operation that never ran.

**Decision.** Persist intent and bind the request to the principal and target. Return the original receipt when it is available and the request still matches. Keep uncertain work visible for investigation. Separate the action of reading status from submitting a new invocation.

**Consequence.** Recovery sometimes requires an operator to inspect an external system. The local operation ID is useful for correlation but cannot prove an arbitrary external effect. Pass a stable application-level correlation ID when a downstream system supports one.

**Before changing this.** Inject a lost reply after the observable effect. Query with the original key, then change one input to the same request. Check that the test observes one effect, an accurate result or explicit uncertainty, and a conflict for a changed request. See [HTTP walkthrough](http-walkthrough.md) and [error handling](errors.md).

## Reports have their own retention window

**Problem.** A developer wants a failing test report even if the workspace costs resources and should disappear immediately after execution.

**Decision.** The run captures eligible outputs under requested collection paths. The controller stores artifact metadata and bytes separately from the disposable workspace. The result exposes the guest exit, collection state and cleanup state independently.

**Consequence.** You can collect a failing report after cleanup. A file that already existed and did not change may be ineligible. A successful process can still have a collection failure. The single-host artifact window is 24 hours, so copy evidence to your approved store before the window closes.

**Before changing this.** Test an existing unchanged report, a new failing XML file, an inaccessible destination and a lost client after collection. Check that a reader from another project cannot obtain the report. Use the [CI example](ci.md) to verify how the result is consumed.

## File forks and live forks are different operations

**Problem.** A developer comparing patches wants independent files. A researcher comparing continuations may also need a loaded index, a random value in memory and an open file at the current offset. A fresh interpreter cannot recover those from the source files alone.

**Decision.** Require an explicit fork mode. Only the qualified offline Firecracker path offers the documented live mode. The caller must request it while an eligible command is active. The controller separates preparation from release so it can make a recovery decision if preparation is interrupted.

**Consequence.** A request for live execution can be rejected even when a files-only fork would work. Preserved memory can hold sensitive data. Keep children within the same trust boundary. The extra work of capturing and restoring a machine can cost more than rerunning a small initialization.

**Before changing this.** Verify each child's memory marker, open offset, distinct input and independent writes. Terminate the controller before commitment and again after release. Measure time to correct results, including setup and teardown. Follow [fork recovery](fork-recovery.md) and [benchmark interpretation](benchmarks.md).

## Propose a design change

In a pull request, identify the current invariant, a workload it prevents or slows down, the minimum change that addresses it, and one failure you can reproduce. Name the state that survives a crash, the component that can retire it and the way an older client will observe the change. Link a [regression test](testing.md) and the [affected guide](code-tour.md).
