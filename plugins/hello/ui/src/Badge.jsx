import { useEffect, useState } from "react";
import { onEvent } from "@stack-orchestrator/ui-sdk";
import "./style.css";

// The overlay.badges slot passes the overlay it is drawing. The badge counts
// the greetings the plugin's server part has sent since the app opened.
export default function Badge({ overlay }) {
  const [greetings, setGreetings] = useState(0);
  useEffect(() => onEvent("hello.greeted", () => setGreetings((n) => n + 1)), []);
  return (
    <span className="rounded-md bg-secondary px-2 py-0.5 text-xs text-secondary-foreground">
      hello · {greetings} {greetings === 1 ? "greeting" : "greetings"} · {overlay.repos.length}{" "}
      {overlay.repos.length === 1 ? "repo" : "repos"}
    </span>
  );
}
