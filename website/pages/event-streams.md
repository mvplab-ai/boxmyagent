# Reconnect to command output without replaying work

A command has one ordered stream containing standard output, standard error, gap notices and a final event. Keep its command ID and the sequence number of the last event you saved. You can disconnect, resume from that number and check the outcome without launching another process.

## Start a command and detach the reader

Use a disposable project with an offline Python 3 guest. The examples require `read`, `create`, `exec`, `export` and `destroy` permissions. Set `BOXMYAGENT_URL` and `BOXMYAGENT_API_KEY` as described in the [quickstart](quickstart.md). Run the following in an interactive shell.

```sh
created=$(boxmyagent --json create --network none)
box=$(printf '%s' "$created" | python3 -c 'import json,sys; print(json.load(sys.stdin)["id"])')
cmd=$(boxmyagent exec "$box" --detach --timeout 45 -- python3 -u -c '
import sys, time
for step in range(10):
    print("step", step)
    if step == 3:
        print("checkpoint", file=sys.stderr)
    time.sleep(1)
')
printf 'Sandbox %s and command %s\n' "$box" "$cmd"
boxmyagent logs "$cmd" --follow
```

Press Ctrl+C during `logs --follow`. That detaches the reader. The command continues. Ctrl+C during an ordinary foreground `run` or `exec` requests cancellation instead. See [command execution](command-execution.md) for the job lifecycle.

```sh
boxmyagent status "$cmd"
boxmyagent --json logs "$cmd" --after-seq 0
```

A detached `exec` returns the command ID. For a checkout run, read `command_id` from `boxmyagent --json status run_ID` first. Use the run ID for reports and the command ID for logs. When you lose a run's initial response, `boxmyagent resume-run --last` uses the saved submission for the same checkout and principal.

![A reader has saved events through sequence 7. A request with after_seq equal to 7 returns the available events starting at 8. When the saved page ends at sequence 10, next_seq is 11. Resume from 10 to avoid skipping 11.](figures/stream-cursor.svg)
Save each event before advancing. Here next_seq is 11, but the last saved event is 10. Resume with after_seq=10.

## Advance the cursor correctly

`GET /v1/commands/{cid}/output?after_seq=0` requests every available event. The bound is exclusive. After saving sequence 7, request `after_seq=7`. A command's standard output and standard error share one counter. A chunk may contain part of a line or several lines.

| Field | How to use it |
| --- | --- |
| `items` | Process records in order. An empty page can mean there is no new output yet. |
| `seq` | Persist the sequence after recording that event, including a gap or terminal event. |
| `first_available_seq` | Earliest retained output position. An older cursor can receive a retention gap first. |
| `next_seq` | One past the last currently published event. Passing this as `after_seq` can skip a new event. |
| `state` | Current job state. Read command status for the outcome and exit code. |

The controller retains at most 10 MiB and 4,096 output chunks per command. It evicts the oldest chunks when either limit is exceeded. A long-running command can lose early output before it exits.

## Save events and resume with Python

This example uses the [Python SDK](sdk.md) and SQLite from the standard library. A stored event is also the cursor, so a crash cannot advance a separate cursor beyond the saved data. Use a private client directory outside the synced checkout. Output can contain sensitive text.

From the source checkout, keep the same shell variables and prepare a new database once.

```sh
umask 077
export PYTHONPATH="$PWD/sdk/python"
export COMMAND_ID="$cmd"
export OUTPUT_DB="$(mktemp -d)/events.sqlite"
```

Save this as a Python script. Run it again with the same `OUTPUT_DB` and `COMMAND_ID` to resume. It uses only GET requests. After five consecutive transport errors it stops and leaves the saved cursor intact.

```python
import json
import os
import sqlite3
import time
from boxmyagent import APIError, Client

api = Client(timeout=15)
health = api.request("GET", "/health")
cmd = api.command(os.environ["COMMAND_ID"])
scope = json.dumps([os.environ["BOXMYAGENT_URL"], health.project, health.principal_id, cmd.id])
db = sqlite3.connect(os.environ["OUTPUT_DB"])
db.execute("CREATE TABLE IF NOT EXISTS events (scope TEXT, seq INTEGER, body TEXT, PRIMARY KEY(scope, seq))")
terminal = {"exit", "failed", "cancelled", "timed_out", "interrupted"}
last = db.execute("SELECT seq, body FROM events WHERE scope=? ORDER BY seq DESC LIMIT 1",
                  (scope,)).fetchone()
after = last[0] if last else 0
done = bool(last and json.loads(last[1])["type"] in terminal)
failures = 0
while not done:
    try:
        page = cmd.output(after_seq=after)
    except APIError as error:
        failures += 1
        if error.code != "transport_error" or failures >= 5:
            raise
        time.sleep(min(2 ** failures, 10))
        continue
    failures = 0
    with db:
        for event in page["items"]:
            if event["seq"] <= after:
                continue
            db.execute("INSERT INTO events VALUES (?, ?, ?)",
                       (scope, event["seq"], json.dumps(event)))
            after = event["seq"]
            done = event["type"] in terminal
    if not done:
        time.sleep(0.5)
print("Saved through sequence", after)
for row in db.execute("SELECT body FROM events WHERE scope=? ORDER BY seq", (scope,)):
    event = json.loads(row[0])
    print(event["seq"], event["type"], event.get("stream", ""), event.get("reason", ""))
db.close()
status = cmd.status()
print(status.state, status.outcome, status.exit_code)
```

For the example command, expect an `exit` event and the status `succeeded exited 0`. A process can also emit `exit` with a nonzero exit code. A failed status request after receiving a final event only requires another status read.

## Follow the same stream with server-sent events

Add `follow=true` for a continuous `text/event-stream` response. The example uses curl with header input from standard input. Use an HTTPS origin or trusted numeric loopback connection. Set `after` to the last saved event number, or zero for a first read.

```sh
after=0
printf 'Authorization: Bearer %s\n' "$BOXMYAGENT_API_KEY" |
  curl -q --silent --show-error --no-buffer --fail-with-body --header @- \
    "${BOXMYAGENT_URL%/}/v1/commands/$cmd/output?after_seq=$after&follow=true"
```

An illustrative event looks like this. The blank line ends the event.

```text
id: 7
event: output
data: {"seq":7,"type":"output","stream":"stdout","data":"step 5\n"}

```

Read complete events before saving the cursor. Reconnect with an explicit `after_seq` query parameter. The controller reads that parameter and does not use `Last-Event-ID` as a substitute. A socket closing without a terminal event can indicate a revoked credential, a restart or an interrupted link. Read status and reconnect to the original command. If you already saved the terminal event, a follow request after its sequence can close with no events.

## Handle missing data honestly

A gap is part of the stream. Save it with the other records and mark the transcript incomplete. Use the gap's own `seq` for the next request. The controller can still deliver a separate final event after a gap.

| Gap reason | Meaning | Action |
| --- | --- | --- |
| `retention` | Earlier chunks aged out of the bounded output window. | Save the missing range and retrieve any retained reports. |
| `damaged` | An output segment was missing or failed its integrity check. | Preserve the command ID and sequence for storage investigation. |
| `index_unavailable` | The controller could not account for an indexed range. | Keep the last verified cursor and the gap record for review. |
| `unknown_tail` | The controller lost the end of a dispatched command's output. | Treat the final outcome as uncertain and inspect durable effects before considering another execution. |

For a bounded gap, `from_seq` and `to_seq` describe the inclusive missing range. An unknown tail has `to_seq: null`. It still has a numeric `seq`. For example, output at 1, an unknown tail at 2 and an interruption at 3 produce `next_seq: 4`. A reader that saved the gap requests `after_seq=2` to recover the interruption.

## Send input or open a terminal

A direct command can accept input while its pipe is open. A run starts with closed standard input. Once the previous example has finished, start this short interactive command in the same sandbox.

```sh
reader=$(boxmyagent exec "$box" --detach --timeout 60 -- python3 -u -c '
print("ready")
print("received", input())
')
boxmyagent logs "$reader"
```

Wait until `ready` appears, repeating the log read if needed. Send one line within the timeout.

```sh
printf 'hello\n' | boxmyagent stdin "$reader" --close
boxmyagent logs "$reader" --follow
boxmyagent status "$reader"
```

Expect `received hello`. Each stdin message is limited to 64 KiB. The API uses `POST /v1/commands/{cid}/stdin` with a string `data` and optional Boolean `close`. A successful write returns 204. If the reply is lost, inspect output before deciding what happened. **Never automatically resend input.**

For an interactive shell, use `boxmyagent terminal "$box"` with the additional `terminal` permission and a guest containing `/bin/sh`. The native client upgrades a WebSocket and carries binary terminal traffic. It does not send an `Origin` header. Type `exit` to close the shell. A disconnect requests termination of the active terminal process. Reopening starts another shell. To inspect earlier output, find the command ID through `GET /v1/sandboxes/{id}/commands` and read its saved stream.

After confirming the sandbox has no active work, remove only the test workspace with `boxmyagent rm "$box"`. Protect or retire the local transcript separately. See [files and artifacts](files-and-artifacts.md) for preserving reports and [API errors](errors.md) for interrupted operations.
