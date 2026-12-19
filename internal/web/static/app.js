// Proximate's frontend: one file of plain JavaScript.

let accessToken = "";  // kept in memory only; the cookie gets a new one after a reload
let signingUp = false; // is the login form creating an account?
let hasProfile = false;
let radius = 1000;     // metres
let position = null;   // where we were at the last "Look around"
let people = [];
let nextCursor = "";

// ── Small helpers ───────────────────────────────────────────────────────────

function get(id) {
  return document.getElementById(id);
}

// make creates an element. Text always goes in through textContent, never
// innerHTML: other people write these names, and innerHTML would run any
// code hidden in them.
function make(tag, className, text) {
  const element = document.createElement(tag);
  element.className = className;
  element.textContent = text || "";
  return element;
}

let toastTimer;
function say(text) {
  get("toast").textContent = text;
  get("toast").classList.add("show");
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => get("toast").classList.remove("show"), 5000);
}

// attempt runs a job with its button switched off, so it can't be pressed
// twice, and shows the error if the job fails.
async function attempt(button, job) {
  if (button.disabled) return;
  button.disabled = true;
  try {
    await job();
  } catch (error) {
    say(error.message);
  }
  button.disabled = false;
}

// ── Talking to the server ───────────────────────────────────────────────────

async function request(method, path, body) {
  const options = { method: method, headers: { Authorization: "Bearer " + accessToken } };
  if (body) options.body = JSON.stringify(body);

  let response;
  try {
    response = await fetch(path, options);
  } catch {
    throw new Error("Can't reach Proximate. Check your connection.");
  }
  // While the server restarts, the reply may not be JSON.
  const data = await response.json().catch(() => ({ error: "something went wrong, try again" }));
  if (!response.ok) {
    const error = new Error(data.error[0].toUpperCase() + data.error.slice(1) + ".");
    error.status = response.status;
    throw error;
  }
  return data;
}

async function refreshToken() {
  const data = await request("POST", "/auth/refresh");
  accessToken = data.access_token;
}

// api is request for someone who is logged in. Access tokens last only 15
// minutes, so on a 401 it gets a new one and tries once more.
async function api(method, path, body) {
  try {
    return await request(method, path, body);
  } catch (error) {
    if (error.status !== 401) throw error;
  }
  try {
    await refreshToken();
  } catch (error) {
    if (error.status === 401) location.reload(); // the login has ended
    throw error;
  }
  return request(method, path, body);
}

// ── Starting and switching screens ──────────────────────────────────────────

async function start() {
  try {
    await refreshToken(); // works only if the browser has a valid cookie
  } catch (error) {
    if (error.status !== 401) say(error.message);
    get("login").hidden = false;
    return;
  }
  await openApp();
}

async function openApp() {
  let profile = null;
  try {
    profile = await api("GET", "/profile/me");
  } catch (error) {
    if (error.status !== 404) return say(error.message); // 404: no profile yet
  }
  get("login").hidden = true;
  get("app").hidden = false;
  drawProfile(profile);
  openScreen(hasProfile ? "nearby" : "you");
}

function openScreen(name) {
  for (const screen of ["nearby", "you"]) {
    get(screen).hidden = screen !== name;
    get(screen + "-tab").classList.toggle("active", screen === name);
  }
  scrollTo(0, 0);
}

// ── Log in, sign up, log out ────────────────────────────────────────────────

get("login-switch").onclick = function () {
  signingUp = !signingUp;
  get("login-button").textContent = signingUp ? "Create account" : "Log in";
  get("login-question").textContent = signingUp ? "Already have an account?" : "New here?";
  get("login-switch").textContent = signingUp ? "Log in" : "Create an account";
};

get("login-form").onsubmit = function (event) {
  event.preventDefault(); // or the browser would reload the page
  const form = get("login-form");
  attempt(get("login-button"), async function () {
    const data = await request("POST", signingUp ? "/auth/register" : "/auth/login", {
      email: form.email.value,
      password: form.password.value,
      remember: form.remember.checked,
    });
    accessToken = data.access_token;
    form.reset();
    await openApp();
  });
};

get("logout").onclick = function () {
  attempt(get("logout"), async function () {
    await request("POST", "/auth/logout");
    location.reload(); // also wipes everything this page remembers
  });
};

// ── Nearby ──────────────────────────────────────────────────────────────────

// lookAround is the only thing that reads the device's location. It runs
// when someone taps Nearby or "Look around", never by itself.
async function lookAround() {
  get("ring").classList.add("busy");
  try {
    position = await findPosition();
    await loadPeople();
    await api("PUT", "/location", { latitude: position.latitude, longitude: position.longitude });
  } finally {
    get("ring").classList.remove("busy");
  }
}

function findPosition() {
  return new Promise(function (resolve, reject) {
    navigator.geolocation.getCurrentPosition(
      (found) => resolve(found.coords),
      (error) => reject(new Error(error.code === error.PERMISSION_DENIED
        ? "Location is blocked. Allow it for this site, then try again."
        : "Couldn't find your location. Check that it's turned on.")),
      { enableHighAccuracy: true, timeout: 15000 },
    );
  });
}

async function loadPeople() {
  people = [];
  nextCursor = "";
  await loadMorePeople();
}

async function loadMorePeople() {
  const page = await api("GET", "/nearby?radius=" + radius + "&lat=" + position.latitude +
    "&lng=" + position.longitude + "&cursor=" + nextCursor);
  people = people.concat(page.users);
  nextCursor = page.next_cursor || "";
  drawPeople();
}

function drawPeople() {
  const list = get("people");
  list.replaceChildren();
  let distance = "";
  for (const person of people) { // closest first, so each group stays together
    if (person.distance_bucket !== distance) {
      distance = person.distance_bucket;
      list.append(make("h2", "label", distance));
    }
    list.append(drawPerson(person));
  }
  get("count").textContent = people.length + (nextCursor ? "+" : "");
  get("summary").textContent = people.length ? "Closest first. Distances are approximate." : "";
  get("more").hidden = nextCursor === "";
  get("empty").hidden = people.length > 0;
}

// What each status from the server is called, and which buttons it gets.
const STATUS_NAMES = {
  pending_outgoing: "Requested",
  pending_incoming: "Wants to connect",
  connected: "Connected",
};
const BUTTONS = {
  none: [["Connect", ""]],
  pending_outgoing: [["Cancel", "/cancel"]],
  pending_incoming: [["Accept", "/accept"], ["Decline", "/decline"]],
  connected: [],
};

function drawPerson(person) {
  const status = person.connection_status;

  const chips = make("div", "chips");
  if (STATUS_NAMES[status]) chips.append(make("span", "chip " + status, STATUS_NAMES[status]));
  for (const skill of person.skills || []) chips.append(make("span", "chip", skill));
  if (person.linkedin_url) { // the server sends it for connections only
    const link = make("a", "chip", "LinkedIn ↗");
    link.href = person.linkedin_url;
    link.target = "_blank";
    link.rel = "noopener noreferrer";
    chips.append(link);
  }

  const about = make("div", "about");
  about.append(make("h3", "", person.name));
  about.append(make("p", "sub", person.headline + " at " + person.company_name));
  if (person.bio) about.append(make("p", "bio", person.bio));
  about.append(chips);

  const buttons = make("div", "buttons");
  for (const [name, path] of BUTTONS[status]) {
    const button = make("button", name === "Accept" ? "button" : "button quiet", name);
    button.onclick = () => attempt(button, () => changeConnection(person, path));
    buttons.append(button);
  }

  const row = make("article", "person");
  row.append(drawAvatar(person), about, buttons);
  return row;
}

// Initials on a colour picked from the user's ID, so it never changes.
function drawAvatar(person) {
  const words = person.name.split(" ");
  const initials = words[0][0] + (words.length > 1 ? words[words.length - 1][0] : "");
  const colour = parseInt(person.id[0], 16) % 6;
  return make("div", "avatar colour-" + colour, initials.toUpperCase());
}

async function changeConnection(person, path) {
  const result = await api("POST", "/connections/" + person.id + path);
  person.connection_status = result.status;
  if (result.status === "connected") {
    const profile = await api("GET", "/profile/" + person.id);
    person.linkedin_url = profile.linkedin_url;
    say("You and " + person.name + " are connected.");
  }
  drawPeople();
}

get("look").onclick = () => attempt(get("look"), lookAround);
get("more").onclick = () => attempt(get("more"), loadMorePeople);
get("nearby-tab").onclick = function () {
  openScreen("nearby");
  attempt(get("look"), lookAround);
};

const distanceButtons = document.querySelectorAll("#distances button");
function chooseDistance(metres) {
  radius = metres;
  for (const button of distanceButtons) button.classList.toggle("active", button.value === String(metres));
}
for (const button of distanceButtons) {
  button.onclick = function () {
    if (get("look").disabled) return; // still busy with the last search
    chooseDistance(Number(button.value));
    // Search again from the same place, without reading the location again.
    if (position) attempt(get("look"), loadPeople);
  };
}

// ── You ─────────────────────────────────────────────────────────────────────

const PROFILE_FIELDS = ["name", "headline", "company_name", "bio", "linkedin_url"];

// drawProfile fills the form. With no profile yet, this screen is the last
// step of signing up, so everything else stays hidden until it is saved.
function drawProfile(profile) {
  hasProfile = profile !== null;
  get("side").hidden = !hasProfile;
  get("settings").hidden = !hasProfile;
  if (!hasProfile) return;

  const form = get("profile-form");
  for (const field of PROFILE_FIELDS) form.elements[field].value = profile[field] || "";
  form.elements.skills.value = (profile.skills || []).join(", ");
  get("first-name").textContent = profile.name.split(" ")[0];
}

get("profile-form").onsubmit = function (event) {
  event.preventDefault();
  const form = get("profile-form");
  const details = { skills: form.elements.skills.value.split(",") };
  for (const field of PROFILE_FIELDS) details[field] = form.elements[field].value;

  attempt(get("save"), async function () {
    const isNew = !hasProfile;
    drawProfile(await api(isNew ? "POST" : "PUT", "/profile", details));
    say("Profile saved.");
    if (isNew) openScreen("nearby");
  });
};

get("you-tab").onclick = async function () {
  openScreen("you");
  try {
    get("visible").checked = (await api("GET", "/visibility")).visible;
  } catch (error) {
    say(error.message);
  }
};

get("visible").onchange = function () {
  const visible = get("visible").checked;
  attempt(get("visible"), async function () {
    try {
      await api("PUT", "/visibility", { visible: visible });
    } catch (error) {
      get("visible").checked = !visible; // it wasn't saved, so put it back
      throw error;
    }
    say(visible ? "People nearby can see you." : "You're hidden. You can't see others either.");
  });
};

// ── Theme, date and greeting ────────────────────────────────────────────────

get("theme").onclick = function () {
  const page = document.documentElement;
  page.dataset.theme = page.dataset.theme === "dark" ? "light" : "dark";
  localStorage.setItem("theme", page.dataset.theme);
};

const now = new Date();
const hour = now.getHours();
get("date").textContent = now.toLocaleDateString("en-GB", { weekday: "long", day: "numeric", month: "long" });
get("time-of-day").textContent = hour >= 5 && hour < 12 ? "morning" : hour >= 12 && hour < 17 ? "afternoon" : "evening";

chooseDistance(1000);
start();