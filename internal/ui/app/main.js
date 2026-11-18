// TYSON//OS entry: the prototype's page, fed by fixture data until the live adapter lands (Task 3).
import { fixtureData } from "./fixture.js";
import { start } from "./app.js";

// What the page shows with no data at all: empty lists, no loops, no runners.
function emptyData() {
  return {
    SNAP: { loops: [], details: {}, builds: { active: [], history: [], runners: [] }, at: Date.now() },
    BOARD: { at: Date.now(), items: [] },
    STEPS: {},
    JOBS: {},
    BRAIN: null,
    NEEDS: { loops: [], issues: [] },
  };
}

// Fixture mode (the parity run injects window.TYSON_FIXTURE): show the injected data, never touch /api.
const fx = fixtureData(window);
start(fx || emptyData(), null);
