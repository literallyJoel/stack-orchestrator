import React from "react";
import ReactDOM from "react-dom/client";
import App from "./App";
import "./styles.css";
import { kind, loadPermissions } from "@/lib/host";
import { initializeTheme } from "./lib/theme";
import { ErrorBoundary } from "./components/ErrorBoundary";

initializeTheme();

const root = ReactDOM.createRoot(document.getElementById("root") as HTMLElement);
if (kind === "web") {
  root.render(<p className="p-4 text-sm text-muted-foreground" role="status">Connecting to the server…</p>);
}

// Wait for the browser's permissions before rendering any controls.
loadPermissions()
  .catch(() => {})
  .then(() =>
    root.render(
      <React.StrictMode>
        <ErrorBoundary>
          <App />
        </ErrorBoundary>
      </React.StrictMode>,
    ),
  );
