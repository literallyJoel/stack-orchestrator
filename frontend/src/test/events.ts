const bus = new EventTarget();

// Stands in for lib/host's onEvent in tests.
export function onEvent<T>(name: string, listener: (event: { data: T }) => void) {
  const receive = (event: Event) => listener({ data: (event as CustomEvent<T>).detail });
  bus.addEventListener(name, receive);
  return () => bus.removeEventListener(name, receive);
}

export function emit<T>(name: string, data: T) {
  bus.dispatchEvent(new CustomEvent(name, { detail: data }));
}

export function deferred<T>() {
  let resolve!: (value: T) => void;
  let reject!: (error: unknown) => void;
  const promise = new Promise<T>((done, fail) => {
    resolve = done;
    reject = fail;
  });
  return { promise, resolve, reject };
}
