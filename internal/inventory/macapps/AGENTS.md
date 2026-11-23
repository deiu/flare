# internal/inventory/macapps: the Mac app scan

Reads each app's Info.plist in the Applications folders, the Firefox and Chrome update channel, the Chromium or Gecko engine version of a browser, and whether an update waits for a relaunch.

- `AppInfo.AppStore`: the copy came from the App Store when `Contents/_MASReceipt/receipt` is a regular file. The file is never read. It is in the fingerprint and not in `componentID`.
