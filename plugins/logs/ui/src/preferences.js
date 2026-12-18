// Storage can be unavailable in a private web view. Keep searches usable
// and let the caller indicate when a preference could not be saved.
export function readPreference(key) {
  try {
    return JSON.parse(localStorage.getItem("so:logs:" + key));
  } catch {
    return null;
  }
}

export function savePreference(key, value) {
  try {
    localStorage.setItem("so:logs:" + key, JSON.stringify(value));
    return true;
  } catch {
    return false;
  }
}
