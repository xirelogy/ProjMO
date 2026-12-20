"""Run after make build with python3 tests/test_reservation_elicitation.py."""

import runpy
import subprocess
import sys
import unittest
from pathlib import Path


SCRIPT = Path(__file__).with_name("reservation-elicitation.py")
BINARY = SCRIPT.resolve().parents[1] / "bin/projmo"
client = runpy.run_path(str(SCRIPT))["client"]


class OverlappingPrompts(unittest.TestCase):
    def run_case(self, answer):
        # The interactive client is waiting on a form when a third process
        # completes an independently approved revocation of the same ID.
        with subprocess.Popen(
            [sys.executable, "-u", SCRIPT, "--binary", BINARY],
            text=True, stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.STDOUT,
        ) as demo:
            try:
                root = Path(demo.stdout.readline().removeprefix("Disposable PMO ").strip())
                for line in demo.stdout:
                    if line.startswith("Revoke reservation "):
                        reservation_id = line.split()[-1].rstrip("?")
                        break
                else:
                    self.fail("No local revocation prompt")

                def approve(params):
                    self.assertIn(reservation_id, params["message"])
                    return {"action": "accept", "content": {"confirm": True}}

                with client(BINARY, root, approve) as other:
                    result = other("revoke_reservation", reservation_id=reservation_id,
                                   reason="Independent handoff", request_id="other")
                    self.assertTrue(result["released"])
                    self.assertEqual(other("reservations")["reservations"], [])
                output, _ = demo.communicate(answer + "\n", timeout=10)
            finally:
                if demo.poll() is None:
                    demo.communicate("\n", timeout=10)
        self.assertEqual(demo.returncode, 0, output)
        self.assertNotIn("Reservation unchanged", output)
        self.assertIn("no longer active", output)
        self.assertNotIn("PASS", output)

    def test_other_client_revoked_first(self):
        for answer in ("", "decline", "approve", "renew-then-approve"):
            with self.subTest(answer=answer):
                self.run_case(answer)


if __name__ == "__main__":
    unittest.main()
