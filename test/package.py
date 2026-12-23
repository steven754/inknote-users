"""Check the local fnpack archive without extracting it."""
import io
import json
import sys
import tarfile


def files(archive):
    content = {}
    for entry in archive.getmembers():
        if entry.isdir():
            continue
        assert entry.isfile() and entry.name not in content, entry.name
        content[entry.name] = archive.extractfile(entry).read()
    return content


with tarfile.open(sys.argv[1]) as outer:
    bundle = files(outer)
scripts = {"cmd/main"} | {
    f"cmd/{action}_{phase}"
    for action in ("install", "uninstall", "config", "upgrade")
    for phase in ("init", "callback")
}
assert set(bundle) == scripts | {
    "manifest", "wizard/install", "config/privilege", "config/resource",
    "ICON.PNG", "ICON_256.PNG", "app.tgz",
}
manifest = dict(map(str.strip, line.split("=", 1)) for line in bundle["manifest"].decode().splitlines())
assert manifest["appname"] == "inknote-users" and manifest["platform"] == "x86"
assert manifest["service_port"] == "18738"
assert json.loads(bundle["config/privilege"])["defaults"]["run-as"] == "package"
wizard = json.loads(bundle["wizard/install"])[0]["items"]
assert {i["field"] for i in wizard if "field" in i} == {"wizard_inknote_user", "wizard_inknote_password"}
with tarfile.open(fileobj=io.BytesIO(bundle["app.tgz"])) as inner:
    app = files(inner)
    assert inner.getmember("inknote-users").mode & 0o111
assert set(app) - {"config/privilege", "config/resource"} == {
    "inknote-users", "THIRD_PARTY.txt", "ui/config",
    "ui/images/icon_64.png", "ui/images/icon_256.png",
}
entry = json.loads(app["ui/config"])[".url"][manifest["desktop_applaunchname"]]
assert entry["port"] == manifest["service_port"]
binary = app["inknote-users"]
assert binary[:6] == b"\x7fELF\x02\x01" and binary[18:20] == b"\x3e\x00"
print("PASS fnpack archive contents, non-root account, wizard, port, x86_64 ELF")
