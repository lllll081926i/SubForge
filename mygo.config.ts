// SubForge Studio — MyGo v1.0 Windows x64 Packaging Configuration (GPL-3.0-or-later)
export default {
  name: "SubForge Studio",
  id: "org.subforge.studio",
  version: "1.0.0",
  main: "./cmd/subforge",
  copyright: "Copyright (C) 2026 SubForge Contributors (GPL-3.0-or-later)",
  build: {
    env: {
      CGO_ENABLED: "0",
    },
    ldflags: "-s -w",
  },
  windows: {
    arch: ["amd64"],
    subsystem: "windows",
    installer: {
      type: "nsis",
      shortcutName: "SubForge Studio",
      fileAssociations: [
        { ext: ".ass", description: "Advanced SubStation Alpha Subtitle" },
        { ext: ".ssa", description: "SubStation Alpha Subtitle" },
        { ext: ".sup", description: "Blu-ray HDMV PGS Presentation Graphic Stream" },
        { ext: ".srt", description: "SubRip Subtitle" },
      ],
    },
    extraFiles: [
      { from: "libs/", to: "libs/" },
      { from: "scripts/", to: "scripts/" },
    ],
  },
};
