"""TTY input shared by the installer, its SSH sessions and the module confirmations."""

import codecs
import contextlib
import os
import select
import sys
import termios
import tty
import unicodedata


class Cancel(Exception):
    pass


class Back(Exception):
    pass


def colour(value, code):
    if sys.stdout.isatty() and os.environ.get("TERM") != "dumb" and "NO_COLOR" not in os.environ:
        return f"\033[{code}m{value}\033[0m"
    return str(value)


def safe(value):
    return "".join(c for c in str(value) if c.isprintable())


def section(title, purpose="", progress=""):
    print("\n" + colour("━" * 54, 36))
    print(colour("  " + (progress + "  ·  " if progress else "") + title, "1;36"))
    if purpose:
        print("  " + purpose)
    print(colour("━" * 54, 36))


def interactive():
    return sys.stdin.isatty() and sys.stdout.isatty()


def clean(text):
    chars = []
    for c in text:
        if c in ("\x08", "\x7f"):
            if chars:
                chars.pop()
        elif c.isprintable():
            chars.append(c)
        else:
            raise ValueError("Ungültiges Steuerzeichen. Eingabe bitte wiederholen.")
    return "".join(chars)


@contextlib.contextmanager
def keyboard(fd):
    saved = termios.tcgetattr(fd)
    try:
        tty.setcbreak(fd, termios.TCSANOW)
        yield
    finally:
        termios.tcsetattr(fd, termios.TCSADRAIN, saved)


def key(fd):
    decoder = codecs.getincrementaldecoder("utf-8")("replace")
    while True:
        b = os.read(fd, 1)
        if not b or b in (b"\x03", b"\x04"):
            raise Cancel()
        if b == b"\x1b":
            seq = b""
            while len(seq) < 12 and select.select([fd], [], [], 0.15)[0]:
                part = os.read(fd, 1)
                if not part:
                    break
                seq += part
                if len(seq) > 1 and (part.isalpha() or part == b"~"):
                    break
            return {b"[A": "UP", b"[B": "DOWN", b"OA": "UP", b"OB": "DOWN"}.get(seq, "")
        char = decoder.decode(b)
        if char:
            return char


def read(prompt, menu=None, secret=False, fd=None):
    if fd is None and not interactive():
        if secret:
            import getpass

            return getpass.getpass(prompt)
        return clean(input(prompt))
    fd = sys.stdin.fileno() if fd is None else fd
    chars = []
    used = False
    print(prompt, end="", flush=True)
    with keyboard(fd):
        while True:
            k = key(fd)
            if k in ("\r", "\n"):
                print()
                if menu and used and not chars:
                    return menu.result()
                return "".join(chars)
            if k in ("\x08", "\x7f"):
                if chars:
                    c = chars.pop()
                    if not secret:
                        width = 2 if unicodedata.east_asian_width(c) in ("W", "F") else 1
                        print("\b \b" * width, end="", flush=True)
            elif menu and not chars and k in ("UP", "DOWN", " "):
                used = True
                menu.move(k)
                print("\r\033[K" + prompt + menu.hint(), end="", flush=True)
            elif k == "\x15":
                chars.clear()
                print("\r\033[K" + prompt, end="", flush=True)
            elif len(k) == 1 and k.isprintable():
                if used:
                    print("\r\033[K" + prompt, end="", flush=True)
                    used = False
                chars.append(k)
                if not secret:
                    print(k, end="", flush=True)


def ask(label, default="", *, hint=None, navigation=True, fd=None):
    prompt = label + (" [" + safe(default) + "]" if default != "" else "") + " › "
    while True:
        try:
            answer = read(prompt, fd=fd).strip()
        except ValueError as exc:
            print(exc)
            continue
        if navigation and answer.lower() == "z":
            raise Back()
        if navigation and answer == "?":
            print(hint or "Enter übernimmt den Vorschlag. Z geht zurück. In Auswahlmenüs bricht 0 ab.")
            continue
        return answer or str(default)


def entry(label, default="", validate=str, hint=None, optional=False):
    while True:
        text = ask(label, default, hint=hint)
        if not text and not optional:
            print("Dieses Feld ist erforderlich. Mit ? erhalten Sie Hilfe.")
            continue
        try:
            return validate(text)
        except ValueError as exc:
            print(colour(str(exc) or "Ungültige Eingabe. Bitte korrigieren.", 33))


def yes(label, default=False, fd=None):
    while True:
        val = ask(label + " (j/n · 0 Abbrechen)", "j" if default else "n", fd=fd).lower()
        if val == "0":
            raise Cancel()
        if val in ("ja", "j", "y", "yes"):
            return True
        if val in ("nein", "n", "no"):
            return False
        print("Bitte j, n oder 0 eingeben.")


class Cursor:
    def __init__(self, names, multi, default):
        self.names = names
        self.multi = multi
        self.selected = {
            int(i) - 1
            for i in str(default or "").split(",")
            if i.isdecimal() and 1 <= int(i) <= len(names)
        }
        self.index = min(self.selected, default=0)
        self.toggled = False

    def move(self, k):
        if k == " " and self.multi:
            self.toggled = True
            self.selected.symmetric_difference_update({self.index})
        elif k in ("UP", "DOWN"):
            self.index = (self.index + (1 if k == "DOWN" else -1)) % len(self.names)

    def hint(self):
        picked = f" [{self.result() or 'leer'}]" if self.multi else ""
        return f"{self.index + 1} {self.names[self.index]}{picked}"

    def result(self):
        return (
            ",".join(str(i + 1) for i in sorted(self.selected)) if self.multi else str(self.index + 1)
        )


def choose(label, choices, default=None, multiple=False, *, help_text="", enter=None):
    if not choices:
        raise ValueError("Keine passenden Einträge verfügbar.")
    print("\n" + colour(label, 1))
    keys = list(choices)
    cursor = Cursor(list(choices.values()), multiple, default)
    for i, name in enumerate(choices.values()):
        mark = "✓ " if multiple and i in cursor.selected else ""
        print(f"  {i + 1:>2}  {mark}{name}")
    print("   0  Abbrechen     Z  Zurück     ?  Hilfe")
    guide = "↑ ↓ · Leertaste markieren · Nummern mit Komma" if multiple else "↑ ↓ oder Nummer"
    prompt = guide + (f" [{default}]" if default else "") + " › "
    while True:
        try:
            raw = read(prompt, menu=cursor).strip()
            if raw.lower() == "z":
                raise Back()
            if raw == "?":
                print(help_text or "Nummer eingeben oder mit den Pfeiltasten wählen. Enter bestätigt.")
                continue
            if not raw and enter is not None:
                return enter
            if not raw and multiple and cursor.toggled:
                return []
            text = raw or str(default or "")
            values = []
            for token in text.replace(" ", ",").split(","):
                if not token:
                    continue
                if token == "0":
                    raise Cancel()
                if token == "-":
                    if multiple and text == "-":
                        return []
                    raise ValueError()
                if token.isdecimal() and 1 <= int(token) <= len(keys):
                    item = keys[int(token) - 1]
                elif token in choices:
                    item = token
                else:
                    raise ValueError()
                if item not in values:
                    values.append(item)
            if multiple:
                return values
            if len(values) == 1:
                return values[0]
        except ValueError:
            pass
        print("Bitte eine der angezeigten Nummern eingeben.")
