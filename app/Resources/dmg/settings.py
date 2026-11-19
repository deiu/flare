# The layout of the .dmg window, read by dmgbuild. scripts/make-dmg.sh
# installs dmgbuild from requirements.txt beside this file, with every file's
# hash pinned, and runs it (R743, which changes R682).
#
# dmgbuild and not `hdiutil create` with a Finder layout, because the usual way
# to lay out the window asks Finder through AppleScript, and Finder on macOS 26
# keeps the icon positions but drops the background and the icon size (seen in
# the owner's other app, Foxy, whose layout this copies). dmgbuild writes the
# .DS_Store itself, so no Finder runs during the build.
#
# The window is 736x400: the two icons are 300 points apart, with as much room
# beside each as between them, so the window holds what it shows and no more.
# The picture (background.png, from background.svg) is laid out in those
# 736x400 points, with the icons at the centres below, and goes on past them,
# so a window that some Finder opens larger shows more of it and not white.
#
# make-dmg.sh passes the paths with -D, so this file names no folder.
import os

application = defines["app"]
appname = os.path.basename(application)

# HFS+ and UDZO (zlib-compressed, read-only) open on every macOS that Flare
# supports (R682).
filesystem = "HFS+"
format = "UDZO"
files = [application]
symlinks = {"Applications": "/Applications"}
icon = defines["volicon"]
background = defines["background"]

window_rect = ((200, 120), (736, 400))
default_view = "icon-view"
show_status_bar = False
show_tab_view = False
show_toolbar = False
show_pathbar = False
show_sidebar = False

icon_size = 128
text_size = 16
# No hide_extensions, unlike Foxy: dmgbuild hides an extension with
# `SetFile -a E`, which puts Finder information on the app in the image, and
# Finder keeps it when the person drags the app to /Applications. Then
# `codesign --verify --strict` refuses the installed app ("Finder information
# ... not allowed"), and the engine's check that the Flare app started it
# (R189, internal/agent/app.go) uses --strict.
icon_locations = {appname: (218, 180), "Applications": (518, 180)}
