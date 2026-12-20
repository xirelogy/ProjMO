"""Exercise real ProjMO stdio form elicitation on a disposable PMO."""

import argparse
import json
import select
import shlex
import subprocess
import sys
import tempfile
from contextlib import contextmanager
from pathlib import Path

NOTE = "inbox/release-check.md"
JUSTIFICATION = "The release review is changing hands. Please clear the old reservation."


@contextmanager
def client(binary, root, elicit=None):
    """One independent holder per MCP subprocess."""
    with subprocess.Popen(
        [binary, "mcp", "--root", root], text=True,
        stdin=subprocess.PIPE, stdout=subprocess.PIPE,
    ) as proc:
        sequence = 0

        def send(**message):
            print(json.dumps({"jsonrpc": "2.0", **message}), file=proc.stdin, flush=True)

        def request(method, **params):
            nonlocal sequence
            sequence += 1
            send(id=sequence, method=method, params=params)
            for reply in proc.stdout:
                msg = json.loads(reply)
                # Client and server request IDs have independent namespaces.
                if "method" in msg:
                    if "id" not in msg:
                        continue
                    if msg["method"] == "elicitation/create" and elicit:
                        send(id=msg["id"], result=elicit(msg["params"]))
                    else:
                        send(id=msg["id"], error={"code": -32601, "message": "Unsupported"})
                elif msg.get("id") == sequence:
                    if "error" in msg:
                        raise RuntimeError(msg["error"])
                    return msg["result"]
            raise RuntimeError("MCP server disconnected")

        def call(name, **arguments):
            result = request("tools/call", name=name, arguments=arguments)
            if result.get("isError"):
                raise ToolError(result["content"][0]["text"])
            return result["structuredContent"]

        try:
            request("initialize", protocolVersion="2025-06-18",
                    capabilities={"elicitation": {}} if elicit else {},
                    clientInfo={"name": "handoff-test", "version": "1"})
            send(method="notifications/initialized", params={})
            yield call
        finally:
            proc.stdin.close()


class ToolError(RuntimeError):
    pass


def active_reservation(holder, reservation_id):
    rows = holder("reservations", targets=[NOTE])["reservations"]
    return next((r for r in rows if r["reservation_id"] == reservation_id), None)


def native(binary, root, holder, reservation_id):
    # Print a single-session server override. Never edit the user's config.
    config = "mcp_servers.handoff={command=" + json.dumps(str(binary))
    config += ",args=" + json.dumps(["mcp", "--root", str(root)]) + ",tool_timeout_sec=150}"
    print("In another terminal, launch a fresh Codex session with this command:")
    print(shlex.join(["codex", "-c", config]))
    print("Ask Codex to use only the handoff server to list reservations and call")
    print("revoke_reservation with a fresh request_id for each attempt.")
    print(json.dumps({"reservation_id": reservation_id, "reason": JUSTIFICATION}))
    print("First decline the form. Then retry and confirm. Check state after each attempt.")
    while True:
        action = input("Enter to check, renew to change the reservation, quit to end > ").strip()
        if action == "quit":
            return
        if action == "renew":
            import uuid
            try:
                holder("renew_reservation", reservation_id=reservation_id, request_id=str(uuid.uuid4()))
            except ToolError:
                if active_reservation(holder, reservation_id):
                    raise
        row = active_reservation(holder, reservation_id)
        if row is None:
            print("The test reservation is no longer active.")
            return
        print(json.dumps(row, indent=2))


def interactive(binary, root, holder, reservation_id):
    choice = None

    def prompt(params):
        nonlocal choice
        schema = params["requestedSchema"]
        if (params.get("mode", "form") != "form"
                or schema["properties"]["confirm"]["type"] != "boolean"
                or "confirm" not in schema["required"] or reservation_id not in params["message"]):
            raise RuntimeError("Unexpected elicitation form")
        print("\nMCP elicitation/create\n" + params["message"])
        print("\nType approve, decline, or renew-then-approve to test stale approval.")
        print("Enter cancels this request and checks the reservation. Waiting up to 110 seconds > ",
              end="", flush=True)
        choice = sys.stdin.readline().strip() if select.select([sys.stdin], [], [], 110)[0] else ""
        if choice == "renew-then-approve":
            try:
                holder("renew_reservation", reservation_id=reservation_id, request_id="extend")
            except ToolError:
                if active_reservation(holder, reservation_id):
                    raise
                return {"action": "cancel"}
        if choice in ("approve", "renew-then-approve"):
            return {"action": "accept", "content": {"confirm": True}}
        return {"action": "decline" if choice == "decline" else "cancel"}

    with client(binary, root, prompt) as requester:
        try:
            receipt = requester("revoke_reservation", reservation_id=reservation_id,
                                reason=JUSTIFICATION, request_id="handoff")
        except ToolError as exc:
            # A denial only describes this request. Another client can revoke
            # or release the reservation while the local form is open.
            if active_reservation(holder, reservation_id) is None:
                print("The test reservation is no longer active. It may have expired or "
                      "another request may have released it. This prompt did not revoke it.")
                return
            print(str(exc))
            if choice is None or choice == "approve":
                raise
            if choice == "renew-then-approve" and "changed during approval" not in str(exc):
                raise
            print("PASS — reservation retained")
            return
    if choice != "approve" or receipt.get("released") is not True:
        raise RuntimeError("Unexpected revocation result")
    if active_reservation(holder, reservation_id):
        raise RuntimeError("Revocation succeeded but the reservation is still active")
    print("PASS — reservation revoked")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--binary", type=Path, default=Path("bin/projmo"))
    parser.add_argument("--codex", action="store_true", help="Use Codex as the second client")
    args = parser.parse_args()
    binary = args.binary.resolve(strict=True)
    with tempfile.TemporaryDirectory(prefix="projmo-handoff-") as temp:
        root = Path(temp)
        subprocess.run([binary, "init", "--root", root], stdout=subprocess.DEVNULL, check=True)
        (root / NOTE).parent.mkdir(exist_ok=True)
        (root / NOTE).write_text("# Release checklist\n")
        with client(binary, root) as holder:
            holder("report_changes", changes=[{"path": NOTE}], reason="Create fixture", request_id="setup")
            seen = holder("reservations", targets=[NOTE])
            r = holder("reserve", targets=[NOTE], revisions=seen["revisions"], purpose="edit",
                       reason="Agent A is updating the release checklist.", request_id="start")
            print("Disposable PMO", root)
            print("Holder PID", r["reservation"]["holder_pid"], "reserved", NOTE)
            run = native if args.codex else interactive
            run(binary, root, holder, r["reservation_id"])


if __name__ == "__main__":
    main()
