import { Component, type ErrorInfo, type ReactNode } from "react";

// fallback draws the error in place; without it, the error takes the whole screen.
type Props = { children: ReactNode; fallback?: (error: Error) => ReactNode };
type State = { error: Error | null };

export class ErrorBoundary extends Component<Props, State> {
  state: State = { error: null };

  static getDerivedStateFromError(error: Error): State {
    return { error };
  }

  componentDidCatch(error: Error, info: ErrorInfo) {
    console.error(error, info.componentStack);
  }

  render() {
    if (!this.state.error) return this.props.children;
    if (this.props.fallback) return this.props.fallback(this.state.error);
    return (
      <main className="mx-auto flex min-h-screen max-w-xl flex-col justify-center gap-4 p-6">
        <h1 className="text-xl font-semibold">Something went wrong</h1>
        <p className="font-mono text-xs text-muted-foreground">{this.state.error.message}</p>
        <button
          type="button"
          className="w-fit rounded-md border px-3 py-1.5 text-sm"
          onClick={() => window.location.reload()}
        >
          Reload
        </button>
      </main>
    );
  }
}
