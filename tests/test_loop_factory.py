import shutil
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path


ROOT = Path(__file__).resolve().parents[1]
CLI = ROOT / "bin" / "loop-factory"


class LoopFactoryCLITest(unittest.TestCase):
    def setUp(self):
        self.tmp = Path(tempfile.mkdtemp(prefix="loop-factory-test-"))
        self.specs = self.tmp / "factory" / "specs"
        (self.specs / "inbox").mkdir(parents=True)
        (self.specs / "active").mkdir()
        (self.specs / "archive").mkdir()
        self.spec = self.specs / "inbox" / "2026-06-21-chat.md"
        self.spec.write_text(
            """---
id: chat-clickable-streaming
title: Clickable streaming chat TUI
status: inbox
verification:
  - go test ./...
  - bun run e2e:tui
---

# Clickable streaming chat TUI

## Goal

Make chat clickable.

## Acceptance Criteria

- Input accepts punctuation.
- Chat streams responses.

# Grill Gate

- Enter sends.
- Shift+Enter inserts a newline.
""",
            encoding="utf-8",
        )

    def tearDown(self):
        shutil.rmtree(self.tmp)

    def run_cli(self, *args):
        return subprocess.run(
            [sys.executable, str(CLI), *args],
            cwd=self.tmp,
            text=True,
            stdout=subprocess.PIPE,
            stderr=subprocess.PIPE,
            check=False,
        )

    def write_spec(self, queue, name, spec_id, status, metadata=""):
        path = self.specs / queue / name
        path.write_text(
            f"""---
id: {spec_id}
title: {spec_id}
status: {status}
{metadata}---

# {spec_id}
""",
            encoding="utf-8",
        )
        return path

    def queue_snapshot(self):
        return {
            path.relative_to(self.tmp).as_posix(): path.read_text(encoding="utf-8")
            for path in self.specs.rglob("*.md")
        }

    def test_scan_lists_queue_counts_and_inbox_spec(self):
        result = self.run_cli("scan")

        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertIn("inbox: 1", result.stdout)
        self.assertIn("active: 0", result.stdout)
        self.assertIn("chat-clickable-streaming", result.stdout)

    def test_dispatch_renders_codex_prompt_without_staging(self):
        result = self.run_cli("dispatch", "--agent", "codex", "--limit", "1")

        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertIn("Spec: chat-clickable-streaming", result.stdout)
        self.assertIn("Implement only the acceptance criteria", result.stdout)
        self.assertTrue(self.spec.exists())

    def test_dispatch_stage_moves_spec_to_active(self):
        result = self.run_cli(
            "dispatch", "--agent", "codex", "--limit", "1", "--stage"
        )

        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertFalse(self.spec.exists())
        active = self.tmp / "factory" / "specs" / "active" / self.spec.name
        self.assertTrue(active.exists())
        self.assertIn("staged: factory/specs/active/2026-06-21-chat.md", result.stdout)

    def test_dispatch_resumes_one_active_spec_without_moving_inbox(self):
        active = self.specs / "active" / self.spec.name
        active.write_text(
            self.spec.read_text(encoding="utf-8").replace(
                "status: inbox", "status: active", 1
            ),
            encoding="utf-8",
        )
        self.spec.unlink()
        waiting = self.write_spec(
            "inbox", "2026-06-22-waiting.md", "waiting", "inbox"
        )
        before = self.queue_snapshot()

        result = self.run_cli("dispatch", "--stage")

        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertIn("resuming: factory/specs/active/2026-06-21-chat.md", result.stdout)
        self.assertIn("Spec: chat-clickable-streaming", result.stdout)
        self.assertTrue(waiting.exists())
        self.assertEqual(self.queue_snapshot(), before)

    def test_dispatch_rejects_blocked_active_spec_without_moving_inbox(self):
        self.spec.unlink()
        self.write_spec(
            "active",
            "2026-06-21-blocked.md",
            "blocked-active",
            "active",
            "dispatch: blocked\n",
        )
        waiting = self.write_spec(
            "inbox", "2026-06-22-waiting.md", "waiting", "inbox"
        )
        before = self.queue_snapshot()

        result = self.run_cli("dispatch", "--stage")

        self.assertEqual(result.returncode, 2)
        self.assertIn("active spec is blocked: dispatch=blocked", result.stderr)
        self.assertTrue(waiting.exists())
        self.assertEqual(self.queue_snapshot(), before)

    def test_dispatch_skips_blocked_wu13_and_scan_shows_reason(self):
        blocked = self.write_spec(
            "inbox",
            "2026-01-01-wu13.md",
            "litert-external-capability-acceptance",
            "inactive",
            "dispatch: blocked\n",
        )

        result = self.run_cli("dispatch")
        scan = self.run_cli("scan")

        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertIn("Spec: chat-clickable-streaming", result.stdout)
        self.assertNotIn("Spec: litert-external-capability-acceptance", result.stdout)
        self.assertTrue(blocked.exists())
        self.assertIn("[blocked: dispatch=blocked]", scan.stdout)

    def test_dispatch_accepts_exactly_one_accepted_archived_dependency(self):
        self.spec.unlink()
        self.write_spec(
            "archive", "2026-06-20-predecessor.md", "predecessor", "accepted"
        )
        dependent = self.write_spec(
            "inbox",
            "2026-06-21-dependent.md",
            "dependent",
            "inbox",
            "dispatch: ready\ndepends-on:\n  - predecessor\n",
        )

        result = self.run_cli("dispatch", "--stage")

        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertFalse(dependent.exists())
        self.assertIn("Spec: dependent", result.stdout)

    def test_dispatch_does_not_satisfy_dependency_from_same_batch(self):
        self.spec.unlink()
        predecessor = self.write_spec(
            "inbox", "2026-06-20-predecessor.md", "predecessor", "inbox"
        )
        dependent = self.write_spec(
            "inbox",
            "2026-06-21-dependent.md",
            "dependent",
            "inbox",
            "depends-on:\n  - predecessor\n",
        )

        result = self.run_cli("dispatch", "--limit", "2")

        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertIn("Spec: predecessor", result.stdout)
        self.assertNotIn("Spec: dependent", result.stdout)
        self.assertTrue(predecessor.exists())
        self.assertTrue(dependent.exists())

    def test_dispatch_fails_closed_for_malformed_dependency_metadata(self):
        self.spec.write_text(
            self.spec.read_text(encoding="utf-8").replace(
                "verification:\n", "depends-on: predecessor\nverification:\n", 1
            ),
            encoding="utf-8",
        )
        before = self.queue_snapshot()

        result = self.run_cli("dispatch", "--stage")

        self.assertEqual(result.returncode, 2)
        self.assertIn("depends-on must be a list", result.stderr)
        self.assertEqual(self.queue_snapshot(), before)

    def test_dispatch_fails_closed_for_malformed_dependency_list(self):
        self.spec.write_text(
            self.spec.read_text(encoding="utf-8").replace(
                "verification:\n",
                "depends-on:\n- predecessor\nverification:\n",
                1,
            ),
            encoding="utf-8",
        )
        before = self.queue_snapshot()

        result = self.run_cli("dispatch", "--stage")

        self.assertEqual(result.returncode, 2)
        self.assertIn("depends-on must be a list", result.stderr)
        self.assertEqual(self.queue_snapshot(), before)

    def test_dispatch_fails_closed_for_duplicate_dispatch_metadata(self):
        self.spec.write_text(
            self.spec.read_text(encoding="utf-8").replace(
                "status: inbox\n",
                "status: inbox\ndispatch: blocked\ndispatch: ready\n",
                1,
            ),
            encoding="utf-8",
        )
        before = self.queue_snapshot()

        result = self.run_cli("dispatch", "--stage")

        self.assertEqual(result.returncode, 2)
        self.assertIn("dispatch must be ready or blocked", result.stderr)
        self.assertEqual(self.queue_snapshot(), before)

    def test_dispatch_fails_closed_for_duplicate_dependency_metadata(self):
        self.spec.write_text(
            self.spec.read_text(encoding="utf-8").replace(
                "verification:\n",
                "depends-on:\n  - predecessor\ndepends-on:\nverification:\n",
                1,
            ),
            encoding="utf-8",
        )
        before = self.queue_snapshot()

        result = self.run_cli("dispatch", "--stage")

        self.assertEqual(result.returncode, 2)
        self.assertIn("depends-on must be a list", result.stderr)
        self.assertEqual(self.queue_snapshot(), before)

    def test_dispatch_skips_missing_or_unaccepted_dependency(self):
        self.spec.unlink()
        dependent = self.write_spec(
            "inbox",
            "2026-06-21-dependent.md",
            "dependent",
            "inbox",
            "depends-on:\n  - predecessor\n",
        )

        missing = self.run_cli("dispatch", "--stage")
        missing_scan = self.run_cli("scan")
        self.write_spec(
            "archive", "2026-06-20-predecessor.md", "predecessor", "archived"
        )
        unaccepted = self.run_cli("dispatch", "--stage")
        self.write_spec(
            "archive", "2026-06-19-predecessor.md", "predecessor", "accepted"
        )
        before_ambiguous = self.queue_snapshot()
        ambiguous = self.run_cli("dispatch", "--stage")
        ambiguous_scan = self.run_cli("scan")

        self.assertEqual(missing.returncode, 0, missing.stderr)
        self.assertIn("No eligible inbox specs.", missing.stdout)
        self.assertIn("depends-on predecessor missing", missing_scan.stdout)
        self.assertEqual(unaccepted.returncode, 0, unaccepted.stderr)
        self.assertIn("No eligible inbox specs.", unaccepted.stdout)
        self.assertEqual(ambiguous.returncode, 0, ambiguous.stderr)
        self.assertIn("No eligible inbox specs.", ambiguous.stdout)
        self.assertIn("depends-on predecessor ambiguous", ambiguous_scan.stdout)
        self.assertEqual(self.queue_snapshot(), before_ambiguous)
        self.assertTrue(dependent.exists())

    def test_dispatch_rejects_unknown_dispatch_without_writes(self):
        self.spec.write_text(
            self.spec.read_text(encoding="utf-8").replace(
                "status: inbox\n", "status: inbox\ndispatch: paused\n", 1
            ),
            encoding="utf-8",
        )
        before = self.queue_snapshot()

        result = self.run_cli("dispatch", "--stage")

        self.assertEqual(result.returncode, 2)
        self.assertIn("dispatch must be ready or blocked", result.stderr)
        self.assertEqual(self.queue_snapshot(), before)

    def test_dispatch_rejects_multiple_active_specs_without_writes(self):
        active = self.specs / "active" / self.spec.name
        active.write_text(self.spec.read_text(encoding="utf-8"), encoding="utf-8")
        self.spec.unlink()
        self.write_spec("active", "2026-06-22-other.md", "other", "active")
        before = self.queue_snapshot()

        result = self.run_cli("dispatch", "--stage")

        self.assertEqual(result.returncode, 2)
        self.assertIn("multiple active specs", result.stderr)
        self.assertEqual(self.queue_snapshot(), before)

    def test_dispatch_rejects_multi_stage_without_writes(self):
        self.write_spec("inbox", "2026-06-22-other.md", "other", "inbox")
        before = self.queue_snapshot()

        result = self.run_cli("dispatch", "--limit", "2", "--stage")

        self.assertEqual(result.returncode, 2)
        self.assertIn("--stage requires --limit 1", result.stderr)
        self.assertEqual(self.queue_snapshot(), before)

    def test_dispatch_dry_run_renders_independent_batch_without_writes(self):
        self.write_spec("inbox", "2026-06-22-other.md", "other", "inbox")
        before = self.queue_snapshot()

        result = self.run_cli("dispatch", "--limit", "2")

        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertIn("Spec: chat-clickable-streaming", result.stdout)
        self.assertIn("Spec: other", result.stdout)
        self.assertEqual(self.queue_snapshot(), before)

    def test_loop_prompt_renders_builtin_review_gate(self):
        result = self.run_cli(
            "loops", "prompt", "independent-review-gate", "--agent", "codex"
        )

        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertIn("independent-review-gate", result.stdout)
        self.assertIn("Review the active spec implementation", result.stdout)


if __name__ == "__main__":
    unittest.main()
