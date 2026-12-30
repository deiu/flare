"""Stage the optional Network filter before build-app.sh signs either bundle."""

import datetime
import hashlib
import os
import plistlib
import re
import shutil
import subprocess
import sys
from pathlib import Path


host_id = "dev.deiu.flare"
filter_id = host_id + ".filter"
install = "com.apple.developer.system-extension.install"
network = "com.apple.developer.networking.networkextension"
app_id = "com.apple.application-identifier"
team_id = "com.apple.developer.team-identifier"


def profile(name, bundle, team, identity, capability):
    """Check the two profiles before adding any restricted entitlement."""
    path = Path(os.environ[name]).resolve(strict=True)
    data = subprocess.check_output(["security", "cms", "-D", "-i", str(path)])
    info = plistlib.loads(data)
    allowed = info["Entitlements"]
    # security find-identity names the signing certificate by its SHA-1 fingerprint.
    certificates = [hashlib.sha1(cert).hexdigest() for cert in info["DeveloperCertificates"]]
    if (info["ExpirationDate"] <= datetime.datetime.now(datetime.timezone.utc).replace(tzinfo=None)
            or identity.lower() not in certificates
            or allowed.get(team_id) != team or allowed.get(app_id) != team + "." + bundle
            or capability not in allowed.get(network, [])
            or (bundle == host_id and allowed.get(install) is not True)):
        sys.exit(f"{name} must authorize {bundle}, its signing identity and {capability}.")
    return path


def stage(app, binaries, team, identity, distribution):
    """Use the same build and team for XPC, extension replacement and signing."""
    if not re.fullmatch(r"[A-Z0-9]{10}", team) or team == "X836BQV3KR" or identity == "-":
        sys.exit("The Network extension needs a signing identity from the configured team.")
    capability = "content-filter-provider" + ("-systemextension" if distribution == "1" else "")
    host_profile = profile("FLARE_APP_PROFILE", host_id, team, identity, capability)
    filter_profile = profile("FLARE_FILTER_PROFILE", filter_id, team, identity, capability)
    service = team + "." + filter_id
    host = app / "Contents"
    extension = host / "Library/SystemExtensions" / (filter_id + ".systemextension") / "Contents"
    info = plistlib.loads((host / "Info.plist").read_bytes())
    if info["CFBundleIdentifier"] != host_id:
        sys.exit("The Network filter needs the Flare host bundle.")
    usage = "Flare checks outgoing connections and can block matches when you choose Protect."
    info.update(FlareTeamID=team, NSSystemExtensionUsageDescription=usage)
    provider = {
        "CFBundleExecutable": "FlareFilter",
        "CFBundleIdentifier": filter_id,
        "CFBundleName": "Flare Network",
        "CFBundlePackageType": "SYSX",
        "NetworkExtension": {
            "NEMachServiceName": service,
            "NEProviderClasses": {"com.apple.networkextension.filter-data": "FlareFilterProvider"},
        },
    }
    for key in ("CFBundleShortVersionString", "CFBundleVersion", "LSMinimumSystemVersion",
                "FlareTeamID", "NSSystemExtensionUsageDescription"):
        provider[key] = info[key]
    (extension / "MacOS").mkdir(parents=True)
    shutil.copy2(binaries / "FlareFilter", extension / "MacOS/FlareFilter")
    for dest, plist, source in ((host, info, host_profile), (extension, provider, filter_profile)):
        shutil.copyfile(source, dest / "embedded.provisionprofile")
        (dest / "Info.plist").write_bytes(plistlib.dumps(plist))
        # A profile can grant other capabilities. Never copy those into the signature.
        entitlements = {
            team_id: team,
            app_id: team + "." + plist["CFBundleIdentifier"],
            network: [capability],
            "com.apple.security.application-groups": [service],
        }
        if dest == host:
            entitlements[install] = True
        output = app.parent / (plist["CFBundleExecutable"] + ".entitlements")
        output.write_bytes(plistlib.dumps(entitlements))


if __name__ == "__main__":
    stage(Path(sys.argv[1]), Path(sys.argv[2]), *sys.argv[3:])
