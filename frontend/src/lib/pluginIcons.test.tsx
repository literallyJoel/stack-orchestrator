// @vitest-environment jsdom
import { render } from "@testing-library/react";
import { Puzzle, Rocket } from "lucide-react";
import { expect, it } from "vitest";
import schema from "../../../docs/plugins/manifest.schema.json";
import { accentOf, iconOf, PluginIcon, pluginAccents, pluginIcons } from "./pluginIcons";

const placement = schema.$defs.placement.properties;

it("offers exactly the icons and accents the manifest schema allows", () => {
  expect(Object.keys(pluginIcons).sort()).toEqual([...placement.icon.enum].sort());
  expect([...pluginAccents].sort()).toEqual([...placement.accent.enum].sort());
});

it("draws the named icon", () => {
  expect(iconOf("rocket")).toBe(Rocket);
  const { getByTestId } = render(<PluginIcon name="rocket" data-testid="icon" />);
  expect(getByTestId("icon").getAttribute("aria-hidden")).toBe("true");
});

it("falls back to the puzzle piece for no icon, an unknown one and names that are not icons at all", () => {
  for (const name of [undefined, "", "not-an-icon", "Rocket", "constructor", "__proto__", "toString"]) {
    expect(iconOf(name)).toBe(Puzzle);
  }
});

it("falls back to sun for no accent or an unknown one", () => {
  expect(accentOf("teal")).toBe("teal");
  for (const name of [undefined, "", "chartreuse", "Teal", "constructor"]) expect(accentOf(name)).toBe("sun");
});
