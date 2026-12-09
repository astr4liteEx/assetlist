#!/usr/bin/env python3
"""Capture the inventory TUI in a private tmux server.

The test builds from this repository into a temporary directory, copies the
hand-written fixture ``tui/testdata/store.jsonl`` to a private temporary
inventory, then drives the To do, Assets and Components views, the help,
palette and verify states and the missing-inventory error in a detached tmux
server. A second private server opens the same records plus two assessments
(``tui/testdata/store-report.jsonl``) and captures the real Report view from
``inventory summary``. Plain text screenshots are written to
``tui/docs/captures/``; nothing in the workspace or a real inventory is used.

Run it inside the test container, which has Go 1.27 and tmux, from the
inventory repository root::

    ../../refactor/box/run tui/scripts/capture_tmux.py

The script fails if a captured screen is missing its expected text, if the
fixture changes, if the tmux session survives the quit, or if an inventory or
inventory-tui process is left behind.
"""

import argparse
import hashlib
import os
import shutil
import stat
import subprocess
import sys
import tempfile
import time
from pathlib import Path

SCRIPT = Path(__file__).resolve()
TUI_DIR = SCRIPT.parents[1]
REPO = TUI_DIR.parent


def fail(message):
    raise SystemExit(f"capture-tmux: {message}")


class Tmux:
    """One private tmux server, addressed only by its own socket."""

    def __init__(self, socket, env, cwd):
        self.base = ["tmux", "-L", socket, "-f", "/dev/null"]
        self.env = env
        self.cwd = cwd

    def run(self, *args, check=True):
        result = subprocess.run(
            self.base + list(args), cwd=str(self.cwd), env=self.env,
            capture_output=True, text=True,
        )
        if check and result.returncode != 0:
            fail(f"tmux {' '.join(args)}: {result.stderr.strip()}")
        return result

    def keys(self, *keys):
        self.run("send-keys", "-t", "main", *keys)

    def literal(self, text):
        self.run("send-keys", "-t", "main", "-l", text)

    def screen(self):
        return self.run("capture-pane", "-p", "-t", "main").stdout

    def command(self):
        result = self.run(
            "display-message", "-p", "-t", "main", "#{pane_current_command}",
            check=False,
        )
        return result.stdout.strip() if result.returncode == 0 else ""


def sha256(path):
    return hashlib.sha256(path.read_bytes()).hexdigest()


def build(work):
    bindir = work / "bin"
    bindir.mkdir()
    env = os.environ.copy()
    env["GOCACHE"] = str(work / "gocache")
    env["GOTMPDIR"] = str(work / "gotmp")
    env["GOMAXPROCS"] = "1"
    env["GOFLAGS"] = "-p=1"
    (work / "gotmp").mkdir()
    targets = [
        (REPO, "./cmd/inventory", bindir / "inventory"),
        (TUI_DIR, "./cmd/inventory-tui", bindir / "inventory-tui"),
    ]
    for cwd, package, target in targets:
        print(f"capture-tmux: building {target.name}", flush=True)
        subprocess.run(
            ["go", "build", "-o", str(target), package],
            cwd=str(cwd), env=env, check=True,
        )
    return bindir


def processes_for(binaries):
    """PIDs whose /proc/PID/exe is exactly one of the temporary binaries."""
    found = []
    paths = {str(path.resolve()) for path in binaries}
    for entry in os.listdir("/proc"):
        if not entry.isdigit():
            continue
        try:
            exe = os.readlink(f"/proc/{entry}/exe")
        except OSError:
            continue
        if exe in paths:
            found.append((int(entry), exe))
    return found


def no_processes(binaries, when):
    deadline = time.time() + 3
    while time.time() < deadline:
        left = processes_for(binaries)
        if not left:
            return
        time.sleep(0.05)
    fail(f"{when}: processes still running: {processes_for(binaries)}")


def wait_tmux_gone(tmux, when):
    deadline = time.time() + 5
    while time.time() < deadline:
        if tmux.run("has-session", "-t", "main", check=False).returncode != 0:
            return
        time.sleep(0.05)
    fail(f"{when}: the tmux session is still running")


def main():
    parser = argparse.ArgumentParser(
        description="Capture the inventory TUI from a private tmux server.",
        formatter_class=argparse.RawDescriptionHelpFormatter,
        epilog=(
            "Run inside the test container, from the inventory root:\n"
            "  ../../refactor/box/run tui/scripts/capture_tmux.py"
        ),
    )
    parser.add_argument("--captures", type=Path, default=TUI_DIR / "docs" / "captures",
                        help="where to write the .txt screenshots")
    parser.add_argument("--fixture", type=Path, default=TUI_DIR / "testdata" / "store.jsonl",
                        help="the hand-written inventory fixture")
    parser.add_argument("--report-fixture", type=Path,
                        default=TUI_DIR / "testdata" / "store-report.jsonl",
                        help="the hand-written fixture with assessments for Report")
    parser.add_argument("--bin-dir", type=Path,
                        help="use prebuilt inventory and inventory-tui from this directory")
    parser.add_argument("--width", type=int, default=110)
    parser.add_argument("--height", type=int, default=34)
    parser.add_argument("--timeout", type=float, default=10,
                        help="seconds to wait for each screen")
    parser.add_argument("--keep-work", action="store_true",
                        help="keep the temporary build, data and tmux socket")
    args = parser.parse_args()

    if not args.fixture.is_file():
        fail(f"fixture not found: {args.fixture}")
    if not args.report_fixture.is_file():
        fail(f"report fixture not found: {args.report_fixture}")
    args.captures.mkdir(parents=True, exist_ok=True)
    for old in args.captures.glob("[0-9][0-9]-*.txt"):
        old.unlink()

    work = Path(tempfile.mkdtemp(prefix="inventory-tui-capture-"))
    tmux = None
    try:
        data = work / "data"
        data.mkdir(mode=0o700)
        store = data / "inventory.jsonl"
        shutil.copyfile(args.fixture, store)
        os.chmod(store, 0o600)
        before = sha256(store)

        reportdata = work / "report-data"
        reportdata.mkdir(mode=0o700)
        report_store = reportdata / "inventory.jsonl"
        shutil.copyfile(args.report_fixture, report_store)
        os.chmod(report_store, 0o600)
        report_before = sha256(report_store)

        bindir = args.bin_dir.resolve() if args.bin_dir else build(work)
        bins = (bindir / "inventory", bindir / "inventory-tui")
        for binary in bins:
            if not binary.is_file() or not os.access(binary, os.X_OK):
                fail(f"not an executable: {binary}")

        for name in ("home", "cache", "tmp", "tmux"):
            (work / name).mkdir()
        (work / "home" / ".config").mkdir()

        env = os.environ.copy()
        for name in ("TMUX", "TMUX_PANE"):
            env.pop(name, None)
        env.update({
            "PATH": f"{bindir}{os.pathsep}{env.get('PATH', '')}",
            "HOME": str(work / "home"),
            "XDG_CONFIG_HOME": str(work / "home" / ".config"),
            "XDG_CACHE_HOME": str(work / "cache"),
            "TMPDIR": str(work / "tmp"),
            "TMUX_TMPDIR": str(work / "tmux"),
            "NO_COLOR": "1",
            "TERM": "xterm-256color",
            "INVENTORY_FILE": "inventory.jsonl",
            "INVENTORY_BIN": str(bins[0]),
        })
        socket = f"inventory-tui-{os.getpid()}"
        tmux = Tmux(socket, env, work)

        print("capture-tmux: starting a private tmux server", flush=True)
        tmux.run("new-session", "-d", "-s", "main",
                 "-x", str(args.width), "-y", str(args.height),
                 "-c", str(data), "bash", "--norc", "--noprofile")
        tmux.run("set", "-g", "escape-time", "0")
        tmux.run("set", "-g", "status", "off")
        tmux.run("set", "-g", "exit-empty", "on")

        def wait_for(check, what):
            deadline = time.time() + args.timeout
            last = ""
            while time.time() < deadline:
                last = tmux.screen()
                if check(last):
                    return last
                time.sleep(0.05)
            fail(f"timeout waiting for {what}; screen was:\n{last}")

        shots = []

        def shot(name, text):
            lines = [line.rstrip() for line in text.splitlines()]
            while lines and not lines[-1]:
                lines.pop()
            while lines and not lines[0]:
                lines.pop(0)
            path = args.captures / f"{name}.txt"
            path.write_text("\n".join(lines) + "\n")
            shots.append(path.name)
            print(f"capture-tmux: wrote {path.relative_to(REPO)}", flush=True)

        def expect(words, what):
            def check(screen):
                return all(word in screen for word in words)
            return wait_for(check, what)

        tmux.keys("inventory tui --theme terminal", "Enter")
        screen = expect(
            ["inventory  To do  inventory.jsonl", "1 To do · 2 Assets",
             "2 components", "╭─ To do", "C-002  nginx"],
            "the To do view",
        )
        if tmux.command() != "inventory-tui":
            fail(f"the TUI is not the foreground command: {tmux.command()!r}")
        shot("01-todo", screen)

        tmux.keys("j")
        screen = expect(["╭─ C-003  OpenSSH", "rejected and seen again"],
                        "the second To do row")
        shot("02-todo-rejected-row", screen)

        tmux.keys("Enter")
        screen = wait_for(
            lambda s: "╭─ C-003  OpenSSH" in s and "To do: rejected and seen again" in s
            and "╭─ To do" not in s,
            "the expanded To do row",
        )
        shot("03-todo-inspect", screen)

        tmux.keys("Escape")
        expect(["╭─ To do", "C-003  OpenSSH"], "To do after leaving the detail")
        tmux.keys("g", "Tab", "j", "j")
        expect(["╭─ To do", "C-003  OpenSSH"], "the scrolled detail")

        tmux.keys("2")
        screen = expect(["inventory  Assets  inventory.jsonl", "2 assets", "╭─ Assets"],
                        "the Assets view")
        tmux.keys("j")
        screen = expect(["╭─ A-002  db01.example.test", "database host"],
                        "the second asset")
        shot("04-assets", screen)

        tmux.keys("Enter")
        screen = wait_for(
            lambda s: "╭─ A-002  db01.example.test" in s and "Components (1)" in s
            and "╭─ Assets" not in s,
            "the expanded asset",
        )
        shot("05-assets-inspect", screen)
        tmux.keys("Escape")
        expect(["╭─ Assets"], "Assets after leaving the detail")

        tmux.keys("3")
        screen = expect(["inventory  Components  inventory.jsonl", "4 components",
                         "╭─ Components"],
                        "the Components view")
        shot("06-components", screen)

        tmux.keys("f")
        expect(["╭─ Filter Components", "Filter"], "the filter form")
        tmux.literal("nginx")
        tmux.keys("Enter")
        screen = expect(["filter: nginx", "1 component", "C-002  nginx"],
                        "the filtered Components view")
        shot("07-components-filter", screen)
        tmux.keys("C-f")
        expect(["4 components"], "Components after clearing the filter")

        tmux.keys("1")
        expect(["1 To do · 2 Assets", "╭─ To do"], "To do again")
        tmux.keys("v")
        screen = expect(["╭─ Verify", "Note: how it was checked"],
                        "the verify form")
        shot("12-verify-form", screen)
        tmux.keys("Escape")
        wait_for(lambda s: "╭─ Verify" not in s and "╭─ To do" in s,
                 "To do after cancelling the form")

        tmux.keys("q")
        deadline = time.time() + args.timeout
        while time.time() < deadline and tmux.command() != "bash":
            time.sleep(0.05)
        if tmux.command() != "bash":
            fail("q did not return to the shell")
        no_processes(bins, "after quitting the TUI")
        print("capture-tmux: the TUI quit cleanly", flush=True)

        tmux.keys("exit", "Enter")
        wait_tmux_gone(tmux, "after closing the shell")
        no_processes(bins, "after closing the shell")
        print("capture-tmux: no panes or processes left behind", flush=True)

        if sha256(store) != before:
            fail("a read-only capture changed the inventory")
        if stat.S_IMODE(store.stat().st_mode) != 0o600:
            fail("the private inventory is not 0600")
        if stat.S_IMODE(data.stat().st_mode) != 0o700:
            fail("the private data directory is not 0700")

        print("capture-tmux: starting the report server", flush=True)
        tmux.run("new-session", "-d", "-s", "main",
                 "-x", str(args.width), "-y", str(args.height),
                 "-c", str(reportdata), "bash", "--norc", "--noprofile")
        tmux.run("set", "-g", "escape-time", "0")
        tmux.run("set", "-g", "status", "off")
        tmux.run("set", "-g", "exit-empty", "on")
        tmux.keys("inventory tui --theme terminal", "Enter")
        expect(["inventory  To do  inventory.jsonl", "╭─ To do"], "the report run")
        tmux.keys("4")
        screen = expect(["inventory  Report  inventory.jsonl", "2 rows", "╭─ Report",
                         "SUM-48edab0a35c2a35a", "Software: Debian",
                         "CVEs: 1 · worst medium", "Unsupported: no",
                         "EoL Date: 2028-06-30", "db01.example.test"],
                        "the Report view")
        shot("08-report", screen)
        tmux.keys("G")
        screen = expect(["╭─ SUM-b07e1ab9c26c1e93  Apache Tomcat 8.5.62",
                         "Software: Apache Tomcat", "CVEs: 2 · worst critical",
                         "2024-03-31", "web01.example.test"],
                        "the last Report row")
        shot("09-report-last-row", screen)

        tmux.keys("?")
        screen = expect(["╭─ Keys", "List the keys", "Quit"], "the help overlay")
        shot("10-help", screen)
        tmux.keys("Escape")
        wait_for(lambda s: "╭─ Keys" not in s and "inventory  Report" in s,
                 "Report after leaving help")

        tmux.keys("/")
        screen = expect(["╭─ Commands", "verify  Verify"], "the command palette")
        shot("11-palette", screen)
        tmux.keys("Escape")
        wait_for(lambda s: "╭─ Commands" not in s and "inventory  Report" in s,
                 "Report after leaving the palette")

        tmux.keys("q")
        deadline = time.time() + args.timeout
        while time.time() < deadline and tmux.command() != "bash":
            time.sleep(0.05)
        if tmux.command() != "bash":
            fail("the report run did not quit")
        no_processes(bins, "after quitting the report run")
        tmux.keys("exit", "Enter")
        wait_tmux_gone(tmux, "after closing the report shell")
        no_processes(bins, "after closing the report shell")
        print("capture-tmux: the report run closed cleanly", flush=True)

        if sha256(report_store) != report_before:
            fail("the report capture changed its inventory")
        if stat.S_IMODE(report_store.stat().st_mode) != 0o600:
            fail("the private report inventory is not 0600")
        if stat.S_IMODE(reportdata.stat().st_mode) != 0o700:
            fail("the private report data directory is not 0700")

        tmux.run("new-session", "-d", "-s", "main",
                 "-x", str(args.width), "-y", str(args.height),
                 "-c", str(data), "bash", "--norc", "--noprofile")
        tmux.run("set", "-g", "status", "off")
        tmux.keys("inventory tui --file absent.jsonl --theme terminal", "Enter")
        screen = expect(["inventory  To do  absent.jsonl", "The command did not finish",
                         "there is no inventory here"],
                        "the missing-inventory error")
        shot("13-error-missing-file", screen)
        if (data / "absent.jsonl").exists():
            fail("the error run created an inventory file")
        tmux.keys("Escape")
        wait_for(lambda s: "The command did not finish" not in s
                 and "The inventory could not be read" in s,
                 "the empty view after the error")
        tmux.keys("q")
        deadline = time.time() + args.timeout
        while time.time() < deadline and tmux.command() != "bash":
            time.sleep(0.05)
        if tmux.command() != "bash":
            fail("the error run did not quit")
        tmux.keys("exit", "Enter")
        wait_tmux_gone(tmux, "after closing the error session")
        no_processes(bins, "after the error run")
        print("capture-tmux: the error run closed cleanly", flush=True)

        print("capture-tmux: the fixtures are unchanged and private", flush=True)
        print(f"capture-tmux: {len(shots)} captures written to "
              f"{args.captures}", flush=True)
    finally:
        if tmux is not None:
            tmux.run("kill-server", check=False)
        if args.keep_work:
            print(f"capture-tmux: kept {work}", flush=True)
        else:
            shutil.rmtree(work, ignore_errors=True)


if __name__ == "__main__":
    main()
