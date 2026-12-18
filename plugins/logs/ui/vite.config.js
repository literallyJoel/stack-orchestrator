import { defineConfig } from "vite";
import { pluginBuild } from "../../../scripts/plugin-vite.mjs";
import manifest from "../plugin.json" with { type: "json" };

export default defineConfig({
  build: pluginBuild(manifest.ui.placements),
});
