---
name: inventory-stays-on-the-mac
subject: Network requests, logs and files written by the pipeline, the engine, the app and the harness.
requirement: >
  The pipeline sends requests only to the source URLs and the upload endpoint
  in its configuration, with nothing about the Mac; it uploads only the feed
  files. Its HTTP requests carry the `flare-pipeline` User-Agent. The engine
  sends requests only to the feed URL of its build or of `--feed`, or to the
  address that a manifest signed by a trusted key moves the feed to, and never
  sends what it found on the Mac. The one exception is agent access (engine design 12):
  the MCP server gives the findings to the user's local agent, only after a
  person turns access on in a terminal, or in the Flare app's confirmation
  dialog (R189, R191), and every answer carries the privacy note. A prompt that the person copies or opens in an agent app with their own press may hold the findings of one update. The app never sends it: the person sends it. The app sends requests only to the feed (through the engine) and to the update address, and the update check sends nothing about the Mac. The release tool `flare-release` sends only the files of a release to the bucket `flare-downloads`, through the S3 endpoint of the release account, and HEAD requests to the public addresses of `downloads.flarescan.dev`, with the `flare-release` User-Agent; it sends nothing about the Mac. Only the
  harness runs reference tools that send package lists to their own
  services, and only when someone starts it. Private names
  (the owner's repos, apps, packages) never go into a file in Git: layer 3
  results stay outside the repo.
purpose: >
  The main design makes "the inventory goes out of the Mac" an anti-goal; one
  stray request or one committed report would break that promise.
---
