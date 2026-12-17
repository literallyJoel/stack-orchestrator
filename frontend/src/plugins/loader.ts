import { lazy, type ComponentType } from "react";
import { preloadModule } from "react-dom";
import type { Placed } from "./placements";

// One per URL, so every slot that draws a component shares its module.
const components = new Map<string, { attempt: number; component: ComponentType<any> }>();
const stylesheets = new Map<string, Promise<void>>();

/**
 * The placement's component, which loads the first time it is drawn: the
 * plugin's styles, then the chunk that default-exports it. The app serves
 * both from the connected server's bundle (internal/desktop/client_plugins.go).
 */
export function pluginComponent({ plugin, version, component }: Placed, retry = false): ComponentType<any> {
  const base = `/plugins/${plugin}/${version}/`;
  const path = `${base}${component}.js`;
  const cached = components.get(path);
  if (cached && !retry) return cached.component;

  // React.lazy remembers a rejected promise, and browsers can cache a failed
  // import by URL. A manual retry needs a fresh instance of both.
  const attempt = cached ? cached.attempt + 1 : 0;
  const url = attempt ? `${path}?retry=${attempt}` : path;
  const loaded = lazy(async () => {
    preloadModule(url);
    await stylesheet(`${base}style.css`);
    return import(/* @vite-ignore */ url);
  });
  components.set(path, { attempt, component: loaded });
  return loaded;
}

function stylesheet(href: string) {
  let loaded = stylesheets.get(href);
  if (!loaded) {
    loaded = new Promise((resolve, reject) => {
      const link = Object.assign(document.createElement("link"), { rel: "stylesheet", href });
      link.onload = () => resolve();
      link.onerror = () => {
        stylesheets.delete(href);
        link.remove();
        reject(new Error(`${href} did not load`));
      };
      document.head.append(link);
    });
    stylesheets.set(href, loaded);
  }
  return loaded;
}
