import importlib.util
from pathlib import Path
import subprocess
import tempfile
import unittest

spec = importlib.util.spec_from_file_location("release_notes", Path(__file__).with_name("release-notes.py"))
notes = importlib.util.module_from_spec(spec)
spec.loader.exec_module(notes)


class ReleaseNotesTest(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.root = Path(self.temp.name)
        self.git("init", "-b", "main")
        self.git("config", "user.name", "Release Test")
        self.git("config", "user.email", "release-test@example.invalid")
        self.git("config", "commit.gpgsign", "false")
        self.first = self.commit("initial", "首次发布。", "Initial release.")
        self.git("tag", "v1.0.0")
        self.second = self.commit("fix: input", "修复输入。", "Fix input.")
        self.git("tag", "v1.1.0-rc.1")
        self.head = self.commit("feat: phone", "新增手机通知。", "Add phone notifications.")

    def git(self, *args, input=None):
        result = subprocess.run(["git", *args], cwd=self.root, input=input, text=True,
                                encoding="utf-8", capture_output=True, check=True)
        return result.stdout.strip()

    def commit(self, subject, zh=None, en=None):
        message = subject
        if zh is not None:
            message += f"\n\nRelease-Note-zh: {zh}\nRelease-Note-en: {en}\n"
        self.git("-c", "core.hooksPath=/dev/null", "commit", "--allow-empty", "-F", "-", input=message)
        return self.git("rev-parse", "HEAD")

    @staticmethod
    def release(tag, day, draft=False, prerelease=False):
        return {"tag_name": tag, "draft": draft, "prerelease": prerelease,
                "published_at": f"2026-11-{day:02}T00:00:00Z"}

    def test_uses_previous_published_ancestor_including_prereleases(self):
        self.git("checkout", "--orphan", "unrelated")
        self.commit("unrelated", "独立分支。", "Unrelated branch.")
        self.git("tag", "v9.0.0")
        self.git("checkout", "main")
        releases = [self.release("v9.0.0", 30), self.release("missing-draft", 29, draft=True),
                    self.release("v1.0.0", 1), self.release("v1.1.0-rc.1", 2, prerelease=True)]
        self.assertEqual(notes.previous_release(releases, "v1.1.0", self.head, self.root),
                         ("v1.1.0-rc.1", self.second))

    def test_current_release_and_later_publications_are_excluded(self):
        self.git("tag", "v1.1.0")
        releases = [self.release("v1.0.0", 1), self.release("v1.1.0", 2), self.release("v1.1.0-rc.1", 3)]
        self.assertEqual(notes.previous_release(releases, "v1.1.0", self.head, self.root),
                         ("v1.0.0", self.first))

    def test_range_and_chinese_first_with_matching_translations(self):
        entries = notes.changes(self.first, self.head, {}, self.root)
        self.assertEqual([e["sha"] for e in entries], [self.second, self.head])
        body = notes.render("owner/repo", "v1.1.0", "v1.0.0", entries)
        self.assertTrue(body.startswith("## 中文\n"))
        self.assertLess(body.index("修复输入"), body.index("## English"))
        self.assertIn("Fix input.", body.split("## English")[1])
        self.assertNotIn("Initial release.", body)
        self.assertEqual(body.count("/compare/v1.0.0...v1.1.0"), 2)

    def test_missing_translation_fails_and_registry_recovers_history(self):
        head = self.commit("fix: legacy")
        with self.assertRaisesRegex(ValueError, "Missing or invalid bilingual"):
            notes.changes(self.head, head, {}, self.root)
        entry = {head: {"zh": "修复旧行为。", "en": "Fix legacy behavior."}}
        self.assertEqual(notes.changes(self.head, head, entry, self.root)[0]["zh"], "修复旧行为。")
        entry[head]["en"] = "仍然是中文"
        with self.assertRaises(ValueError):
            notes.changes(self.head, head, entry, self.root)

    def test_initial_empty_and_merge_ranges(self):
        self.assertEqual(notes.previous_release([], "v1.1.0", self.head, self.root), (None, None))
        self.assertEqual(len(notes.changes(None, self.head, {}, self.root)), 3)
        self.assertIn("No new commits", notes.render("owner/repo", "v1.1.0", "v1.0.0", []))
        self.git("checkout", "-b", "feature")
        branch_commit = self.commit("implementation without release trailers")
        self.git("checkout", "main")
        self.git("-c", "core.hooksPath=/dev/null", "merge", "--no-ff", "feature", "-m",
                 "Merge feature\n\nRelease-Note-zh: 合并新功能。\nRelease-Note-en: Integrate the new feature.")
        merged = notes.changes(self.head, "HEAD", {}, self.root)
        self.assertEqual(len(merged), 1)
        self.assertNotEqual(merged[0]["sha"], branch_commit)

    def test_registry_can_fill_one_missing_trailer(self):
        head = self.commit("fix: partial\n\nRelease-Note-en: Preserve this translation.")
        registry = {head: {"zh": "补全历史中文说明。", "en": "Older translation."}}
        entry = notes.changes(self.head, head, registry, self.root)[0]
        self.assertEqual(entry["zh"], "补全历史中文说明。")
        self.assertEqual(entry["en"], "Preserve this translation.")


if __name__ == "__main__":
    unittest.main()
