const bus = new EventTarget();

export const Events = {
  On<T>(name: string, listener: (event: { data: T }) => void) {
    const receive = (event: Event) => listener({ data: (event as CustomEvent<T>).detail });
    bus.addEventListener(name, receive);
    return () => bus.removeEventListener(name, receive);
  },
};

export function emit<T>(name: string, data: T) {
  bus.dispatchEvent(new CustomEvent(name, { detail: data }));
}

export function deferred<T>() {
  let resolve!: (value: T) => void;
  const promise = new Promise<T>((done) => { resolve = done; });
  return { promise, resolve };
}
