import { defineConfig } from "vite";
import tailwindcss from "@tailwindcss/vite";
import { pluginBuild } from "../../../scripts/plugin-vite.mjs";
import manifest from "../plugin.json" with { type: "json" };

export default defineConfig({
  plugins: [tailwindcss()],
  build: pluginBuild(manifest.ui.placements),
});
