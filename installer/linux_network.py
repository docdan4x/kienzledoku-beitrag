"""Read local IPv4 configuration without a probe or a connection to another host."""

import ipaddress
import json
import os
import subprocess
from urllib.parse import urlsplit

PRIVATE = tuple(
    map(
        ipaddress.ip_network,
        ("10.0.0.0/8", "192.168.0.0/16", "172.16.0.0/12", "100.64.0.0/10", "127.0.0.0/8"),
    )
)


def candidates(addresses, routes):
    if not isinstance(addresses, list) or not isinstance(routes, list):
        return []
    order = {}
    for route in routes:
        if not isinstance(route, dict) or route.get("dst", "default") not in ("default", "0.0.0.0/0"):
            continue
        dev = route.get("dev")
        metric = route.get("metric", 0)
        if (
            isinstance(dev, str)
            and isinstance(metric, int)
            and (dev not in order or metric < order[dev][0])
        ):
            order[dev] = (metric, route.get("prefsrc"))
    found = {}
    for item in addresses:
        if not isinstance(item, dict):
            continue
        name = item.get("ifname")
        if (
            not isinstance(name, str)
            or not name
            or name.startswith(("lo", "docker", "veth", "virbr", "br-"))
        ):
            continue
        if item.get("operstate") in ("DOWN", "LOWERLAYERDOWN") or "UP" not in (
            item.get("flags") or ["UP"]
        ):
            continue
        for row in item.get("addr_info") or []:
            if not isinstance(row, dict) or row.get("family") != "inet" or row.get("scope") != "global":
                continue
            try:
                subnet = ipaddress.IPv4Interface(f"{row['local']}/{row['prefixlen']}")
            except (KeyError, ValueError):
                continue
            ip = subnet.ip
            if (
                ip.is_link_local
                or ip.is_loopback
                or ip.is_multicast
                or ip.is_unspecified
                or subnet.network.prefixlen in (0, 32)
                or row.get("deprecated")
                or row.get("tentative")
            ):
                continue
            metric, src = order.get(name, (2**32, ""))
            found[(metric, src != str(ip), name, str(ip))] = dict(
                interface=name, ip=str(ip), network=str(subnet.network), default=False
            )
    result = [found[k] for k in sorted(found)]
    if result:
        result[0]["default"] = True
    return result


def detect():
    exe = next(
        (p for p in ("/usr/sbin/ip", "/usr/bin/ip", "/sbin/ip", "/bin/ip") if os.access(p, os.X_OK)),
        None,
    )
    if not exe:
        return []

    def query(*args):
        try:
            return json.loads(
                subprocess.check_output([exe, "-j", "-4", *args], timeout=3, stderr=subprocess.DEVNULL)
            )
        except (ValueError, OSError, subprocess.SubprocessError):
            return []

    return candidates(query("addr", "show"), query("route", "show", "default"))


def networks(text):
    try:
        nets = [ipaddress.IPv4Network(n.strip(), strict=False) for n in text.split(",")]
        if not all(any(n.subnet_of(p) for p in PRIVATE) for n in nets):
            raise ValueError()
    except ValueError:
        raise ValueError("Bitte ein privates IPv4-Netz mit Präfix wie 10.1.1.0/24 eingeben.") from None
    return ",".join(dict.fromkeys(map(str, nets)))


def ipv4(text):
    try:
        addr = ipaddress.IPv4Address(text)
        if addr.is_unspecified or addr.is_multicast:
            raise ValueError()
        return str(addr)
    except ValueError:
        raise ValueError("Bitte eine gültige lokale IPv4-Adresse eingeben.") from None


def port(text):
    if not text.isascii() or not text.isdecimal() or len(text) > 5 or not 1 <= int(text) <= 65535:
        raise ValueError("Der Port muss zwischen 1 und 65535 liegen.")
    return int(text)


def t2med_url(raw):
    from installer.linux_plan import url

    base = raw.strip().rstrip("/")
    path = "/aps/fhir/api/r4"
    if base.endswith(path):
        base = base[: -len(path)]
    if "://" not in base:
        base = "https://" + base
    try:
        if urlsplit(base).port is None:
            base += ":16567"
        return url(base, "ocr") + path
    except ValueError:
        raise ValueError("Bitte eine gültige T2med-IP oder HTTPS-Adresse angeben.") from None
