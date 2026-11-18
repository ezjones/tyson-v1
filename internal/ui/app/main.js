// TYSON//OS entry: the prototype's page, fed by fixture data (parity) or the live adapter (the hub).
import { fixtureData } from "./fixture.js";
import { start } from "./app.js";
import { createStore } from "./store.js";
import { createLive } from "./live.js";

// Fixture mode (the parity run injects window.TYSON_FIXTURE): show the injected data, never touch /api.
const fx = fixtureData(window);
if (fx) {
  start(fx, null);
} else {
  const live = createLive({
    store: createStore(),
    fetch: (...a) => window.fetch(...a),
    setTimeout: (f, ms) => window.setTimeout(f, ms),
    clearTimeout: (t) => window.clearTimeout(t),
    now: () => Date.now(),
    onChange: () => {}, // the redraw lands in Task 4
  });
  window.TYSON_SETTLED = () => live.settled();
  start(live.data, live);
  live.start();
}
