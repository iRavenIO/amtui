# amtui

Shared standard for all our tools (platforms, design, accounts, releases): `../tuikit/.claude/rules/project.md`. Read it before working here.

- One engine on Mac and Linux: Chrome for Testing, which bundles Widevine. amtui downloads it on first run into its own folder (`amtui setup [--update]`).
- The Music-app backend is gone. Do not bring it back.
- susu drives the running player only (`search`, `play`, `pause`). Never start a second player.
