export function liveSnapshot<T>(
  subscribe: (receive: (value: T) => void) => () => void,
  read: () => Promise<T>,
  receive: (value: T) => void,
  failed: (failure: unknown) => void,
) {
  let acceptSnapshot = true;
  const off = subscribe((value) => {
    acceptSnapshot = false;
    receive(value);
  });
  read().then(
    (value) => { if (acceptSnapshot) receive(value); },
    (failure: unknown) => { if (acceptSnapshot) failed(failure); },
  );
  return () => {
    acceptSnapshot = false;
    off();
  };
}
