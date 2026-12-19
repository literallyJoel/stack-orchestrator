import { defineConfig } from "vite";
import { pluginBuild } from "@stack-orchestrator/plugin-ui/vite";
import manifest from "../plugin.json" with { type: "json" };

export default defineConfig({
  build: pluginBuild(manifest.ui.placements),
});
