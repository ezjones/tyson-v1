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
  let app = null; // start() hands back redraw; changes before it exists are picked up by its first derive()
  const live = createLive({
    store: createStore(),
    fetch: (...a) => window.fetch(...a),
    setTimeout: (f, ms) => window.setTimeout(f, ms),
    clearTimeout: (t) => window.clearTimeout(t),
    now: () => Date.now(),
    onChange: (kinds) => { if (app) app.redraw(kinds); },
  });
  window.TYSON_SETTLED = () => live.settled();
  app = start(live.data, live);
  live.start();
}
