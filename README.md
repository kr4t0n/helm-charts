# customized helm charts

- `charts/`: Helm charts, published by chart-releaser (`.github/workflows/release.yml`) on every push to `main`. If a merge publishes nothing because no release run started, run the workflow by hand from the Actions tab on `main`.
  Most build on the in-repo `common` library chart.
- `images/`: container images for charts that have no official upstream image,
  each with its own build workflow:
  - `images/derper`: Tailscale DERP relay (`kr4t0n/derper`), see its README.
  - `images/aria2`: aria2 with the AriaNg web UI (`kr4t0n/aria2`), see its README.
  - `images/wxdl`: wx_channels_download behind a gateway that streams a WeChat
    Channels share link's video (`kr4t0n/wxdl`), see its README.

## Setup

- Prerequisites: [pre-commit](https://pre-commit.com) and [gitleaks](https://github.com/gitleaks/gitleaks) on `PATH`.
- Run `pre-commit install` once per clone, so gitleaks scans each commit with `.gitleaks.toml`. CI runs the same scan over the whole history.
