import { defineConfig } from "vite";
import tailwindcss from "@tailwindcss/vite";
import { pluginBuild } from "@stack-orchestrator/plugin-ui/vite";
import manifest from "../plugin.json" with { type: "json" };

export default defineConfig({
  plugins: [tailwindcss()],
  build: pluginBuild(manifest.ui.placements),
});
