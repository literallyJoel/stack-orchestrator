// First-party plugin bundles share the host's React, SDK and Bandstand.
// Keep names flat and stable for plugin-chunks.mjs to hash after the build.
const shared = {
  react: "/sdk/react.js",
  "react-dom": "/sdk/react-dom.js",
  "react/jsx-runtime": "/sdk/react-jsx-runtime.js",
  "@stack-orchestrator/ui-sdk": "/sdk/ui-sdk.js",
};

export function pluginBuild(placements) {
  const input = {};
  for (const { component } of placements) {
    if (component) input[component] = `src/${component}.jsx`;
  }
  return {
    modulePreload: false,
    rolldownOptions: {
      input,
      external: (id) => Object.hasOwn(shared, id) || id.startsWith("/sdk/bandstand/"),
      preserveEntrySignatures: "strict",
      output: {
        paths: shared,
        entryFileNames: "[name].js",
        chunkFileNames: "[name].js",
        assetFileNames: "[name][extname]",
      },
    },
  };
}
