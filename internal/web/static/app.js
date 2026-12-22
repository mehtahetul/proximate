// Proximate's frontend: one file of plain JavaScript.

let accessToken = "";  // kept in memory only; the cookie gets a new one after a reload
let me = "";           // my user ID
let signingUp = false; // is the login form creating an account?
let hasProfile = false;
let radius = 1000;     // metres
let position = null;   // where we were at the last "Look around"
let people = [];       // the people on the Nearby screen
let nextCursor = "";
let shown = null;      // the profile open in the person sheet, if any
const statuses = {};   // user ID → our last known connection status with them

// ── Small helpers ───────────────────────────────────────────────────────────

function get(id) {
  return document.getElementById(id);
}

// make creates an element. Text always goes in through textContent, never
// innerHTML: other people write these names and messages, and innerHTML
// would run any code hidden in them.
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

function sayError(error) {
  say(error.message);
}

// attempt runs a job with its button switched off, so it can't be pressed
// twice, and shows the error if the job fails.
async function attempt(button, job) {
  if (button.disabled) return;
  button.disabled = true;
  try {
    await job();
  } catch (error) {
    sayError(error);
  }
  button.disabled = false;
}

// initials turns "Meera Iyer" into "MI". Array.from splits by character, so
// a name that starts with an emoji or a Hindi letter isn't cut in half.
function initials(name) {
  const words = name.trim().split(/\s+/);
  const first = Array.from(words[0])[0];
  const last = words.length > 1 ? Array.from(words[words.length - 1])[0] : "";
  return (first + last).toUpperCase();
}

function firstName(name) {
  return name.trim().split(/\s+/)[0];
}

// setBadge shows a count on a tab, or hides it at zero.
function setBadge(tab, count) {
  const badge = get(tab).querySelector(".badge");
  badge.textContent = count > 99 ? "99+" : String(count);
  badge.hidden = count === 0;
}

// ── Dates ───────────────────────────────────────────────────────────────────

const clock = new Intl.DateTimeFormat(undefined, { hour: "numeric", minute: "2-digit" });

// daysAgo counts calendar days, so 11 pm yesterday is 1 day ago at 1 am.
function daysAgo(date) {
  const today = new Date();
  const start = (d) => new Date(d.getFullYear(), d.getMonth(), d.getDate());
  return Math.round((start(today) - start(date)) / 86400000);
}

// dayName labels a day in a chat: "Today", "Yesterday", "Monday 14 Dec".
function dayName(iso) {
  const date = new Date(iso);
  const days = daysAgo(date);
  if (days === 0) return "Today";
  if (days === 1) return "Yesterday";
  return date.toLocaleDateString(undefined, {
    weekday: days < 7 ? "long" : undefined,
    day: "numeric",
    month: "short",
    year: date.getFullYear() === new Date().getFullYear() ? undefined : "numeric",
  });
}

// shortTime is the time shown in the chat list: "4:05 pm", "Yesterday", "Mon", "14 Dec".
function shortTime(iso) {
  const date = new Date(iso);
  const days = daysAgo(date);
  if (days === 0) return clock.format(date);
  if (days === 1) return "Yesterday";
  if (days < 7) return date.toLocaleDateString(undefined, { weekday: "short" });
  return date.toLocaleDateString(undefined, { day: "numeric", month: "short" });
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
    error.data = data;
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
    if (error.status !== 401) sayError(error);
    get("login").hidden = false;
    showGoogle().catch(sayError);
    return;
  }
  await openApp();
}

// What the ?login= codes from the Google callback mean.
const LOGIN_PROBLEMS = {
  "google-failed": "Google sign-in didn't work. Please try again.",
  "google-cancelled": "Google sign-in was cancelled.",
  "google-use-password": "That email already has an account. Log in with your password.",
  "google-other-account": "That email is linked to a different Google account.",
};

// showGoogle shows the button if the server has Google sign-in set up, and
// explains why a sign-in that just came back didn't work.
async function showGoogle() {
  const problem = LOGIN_PROBLEMS[new URLSearchParams(location.search).get("login")];
  if (problem) {
    sayError(new Error(problem));
    history.replaceState(null, "", "/"); // a reload shouldn't say it again
  }
  const providers = await request("GET", "/auth/providers");
  get("google").hidden = !providers.google;
}

async function openApp() {
  let profile = null;
  try {
    profile = await api("GET", "/profile/me");
  } catch (error) {
    if (error.status !== 404) return sayError(error); // 404: no profile yet
  }
  get("login").hidden = true;
  get("app").hidden = false;
  drawProfile(profile);
  openScreen(hasProfile ? "nearby" : "you");
  if (hasProfile) goLive();
}

// goLive loads the badges and opens the socket. It runs once a profile exists.
function goLive() {
  countRequests().catch(sayError);
  loadChats().catch(sayError);
  connectSocket();
}

const SCREENS = ["nearby", "chats", "connections", "you"];

function openScreen(name) {
  for (const screen of SCREENS) {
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

// Google is a page load, not a fetch, so "keep me logged in" goes in the link.
get("google").onclick = function () {
  get("google").href = "/auth/google" + (get("login-form").remember.checked ? "?remember=1" : "");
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
    location.reload(); // also closes the socket and wipes everything this page remembers
  });
};

// ── Connections: one place that changes them, one place that redraws ──────

// The request behind each button. Most are a POST to /connections/<id><path>;
// removing a connection and unblocking are DELETEs.
const ACTIONS = {
  Connect: ["POST", ""],
  Accept: ["POST", "/accept"],
  Decline: ["POST", "/decline"],
  Cancel: ["POST", "/cancel"],
  Remove: ["DELETE", ""],
  Block: ["POST", "/block"],
  Unblock: ["DELETE", "/block"],
};
const BUTTON_STYLES = { Connect: "soft", Message: "soft", Accept: "", Decline: "quiet", Cancel: "quiet", Unblock: "quiet" };

// Which buttons each status gets, and what its chip says.
const BUTTONS = {
  none: ["Connect"],
  pending_outgoing: ["Cancel"],
  pending_incoming: ["Accept", "Decline"],
  connected: ["Message"],
};
const STATUS_NAMES = {
  pending_outgoing: "Requested",
  pending_incoming: "Wants to connect",
  connected: "Connected",
};

// What to say once an action has worked.
const DONE = {
  Remove: (name) => name + " is no longer a connection.",
  Block: (name) => name + " is blocked.",
  Unblock: (name) => name + " is unblocked.",
};

async function act(action, userId, name) {
  const [method, path] = ACTIONS[action];
  let result;
  try {
    result = await api(method, "/connections/" + userId + path);
  } catch (error) {
    // 409 means our screen was out of date. The reply says how things
    // really stand, so show that along with the error.
    if (error.status === 409 && error.data && error.data.status) await statusChanged(userId, error.data.status);
    throw error;
  }
  await statusChanged(userId, result.status);
  if (result.status === "connected") say("You and " + name + " are connected.");
  else if (DONE[action]) say(DONE[action](name));
}

// makeButton makes one of a person's buttons. `person` can come from any
// screen: profiles and lists call the ID user_id, Nearby calls it id.
function makeButton(action, person) {
  const user = { id: person.user_id || person.id, name: person.name, headline: person.headline };
  const button = make("button", "button " + BUTTON_STYLES[action], action);
  button.onclick = () => attempt(button, () =>
    action === "Message" ? startChat(user) : act(action, user.id, user.name));
  return button;
}

// statusChanged updates every screen after your connection with someone
// changes, whether you changed it here, on another device, or they did.
async function statusChanged(userId, status) {
  statuses[userId] = status;
  // LinkedIn appears only once connected, so fetch the profile again then.
  const profile = status === "connected" ? await api("GET", "/profile/" + userId) : null;
  const linkedIn = profile ? profile.linkedin_url : "";

  const person = people.find((p) => p.id === userId);
  if (person) {
    person.connection_status = status;
    person.linkedin_url = linkedIn;
    if (status === "blocked") people.splice(people.indexOf(person), 1);
    drawPeople();
  }

  if (shown && shown.user_id === userId) {
    if (status === "blocked") {
      get("person").close();
    } else {
      shown.connection_status = status;
      shown.linkedin_url = linkedIn;
      drawSheet();
    }
  }

  // A block deletes the chat. Anything else only changes whether you can send.
  const chat = chats.find((c) => c.user_id === userId);
  if (chat) {
    if (status === "blocked") chats.splice(chats.indexOf(chat), 1);
    else chat.connected = status === "connected";
    drawChats();
  }
  if (current && current.user.id === userId) {
    if (status === "blocked") {
      closeChat();
    } else {
      current.connected = status === "connected";
      drawComposer();
    }
  }

  if (!get("connections").hidden) await loadConnections();
  else await countRequests();
  if (!get("you").hidden) await loadBlocked();
}

// ── Nearby ──────────────────────────────────────────────────────────────────

// lookAround is the only thing that reads the device's location. It runs
// when someone taps Nearby or "Look around", never by itself.
async function lookAround() {
  get("radar").classList.add("busy");
  try {
    position = await findPosition();
    await loadPeople();
    await api("PUT", "/location", { latitude: position.latitude, longitude: position.longitude });
  } finally {
    get("radar").classList.remove("busy");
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

// The distances the server reports, closest first. The position in this list
// picks the colour, from warm (close) to cool (far): see .group-0 to .group-4
// in style.css.
const DISTANCES = ["Within 100 m", "100 to 250 m", "250 to 500 m", "500 m to 1 km", "Over 1 km"];

function drawPeople() {
  get("nearby").classList.remove("fresh"); // the radar moves up to make room
  get("people").replaceChildren();
  DISTANCES.forEach(function (distance, number) {
    const group = people.filter((person) => person.distance_bucket === distance);
    if (group.length === 0) return;
    const cards = make("div", "cards");
    cards.append(...group.map(drawCard));
    const section = make("section", "group-" + number);
    section.append(make("h2", "distance", distance), cards);
    get("people").append(section);
  });

  const count = people.length + (nextCursor ? "+" : "");
  get("headline").textContent =
    people.length === 0 ? "Nobody nearby yet" :
    people.length === 1 ? "1 person near you" : count + " people near you";
  get("summary").textContent = people.length
    ? "Rings show how far, not which way. Distances are approximate."
    : "People are listed for 24 hours after they last looked around.";
  get("more").hidden = nextCursor === "";
  drawRadar(get("radar"), people.map((person) => DISTANCES.indexOf(person.distance_bucket)));
}

// drawRadar puts one dot per person on the radar. `groups` is a list of
// distance groups, where 0 is the closest and sits on the inner ring. Dots
// are spread evenly round their ring, because we don't know anyone's direction.
function drawRadar(radar, groups) {
  radar.replaceChildren(make("span", "centre"));
  for (let group = 0; group < DISTANCES.length; group++) {
    const dots = groups.filter((g) => g === group).length;
    for (let i = 0; i < dots; i++) {
      const angle = group * 2 + (2 * Math.PI * i) / dots;
      const radius = 9 + group * 9; // percent of the radar's width
      const dot = make("span", "dot group-" + group);
      dot.style.left = 50 + radius * Math.cos(angle) + "%";
      dot.style.top = 50 + radius * Math.sin(angle) + "%";
      radar.append(dot);
    }
  }
}

// drawChips makes the row of small labels: status, skills and LinkedIn.
function drawChips(person) {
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
  return chips;
}

// opensOnClick makes a whole card or row open someone's profile, except
// when the click was on one of its buttons or links.
function opensOnClick(element, userId, distance) {
  element.classList.add("openable");
  element.onclick = function (event) {
    if (!event.target.closest(".buttons, a")) openPerson(userId, distance);
  };
}

// nameButton is the person's name as a button, so the keyboard can open
// their profile too. Its click reaches the card, which does the opening.
function nameButton(name) {
  const heading = make("h3", "");
  heading.append(make("button", "name", name));
  return heading;
}

function drawCard(person) {
  const about = make("div", "about");
  about.append(nameButton(person.name));
  about.append(make("p", "sub", person.headline + " at " + person.company_name));
  if (person.bio) about.append(make("p", "bio", person.bio));
  about.append(drawChips(person));

  const buttons = make("div", "buttons");
  for (const action of BUTTONS[person.connection_status]) buttons.append(makeButton(action, person));

  const card = make("article", "person");
  card.append(make("div", "avatar", initials(person.name)), about, buttons);
  opensOnClick(card, person.id, person.distance_bucket);
  return card;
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

// ── People: requests and connections ───────────────────────────────────────

// Each list, its heading, and the buttons on its rows.
const LISTS = [
  ["incoming", "Want to connect", ["Accept", "Decline"]],
  ["connected", "Connections", ["Message"]],
  ["outgoing", "Requests you sent", ["Cancel"]],
];

async function loadConnections() {
  const replies = await Promise.all(LISTS.map(([list]) => api("GET", "/connections?status=" + list)));
  const sections = [];
  LISTS.forEach(function ([, title, actions], i) {
    const users = replies[i].users;
    if (users.length === 0) return;
    const section = make("section", "list");
    section.append(make("h2", "label", title + " · " + users.length));
    section.append(...users.map((user) => drawRow(user, actions, true)));
    sections.push(section);
  });
  get("lists").replaceChildren(...sections);
  get("lists-empty").hidden = sections.length > 0;
  setBadge("connections-tab", replies[0].count);
}

// countRequests updates the People badge without loading the whole screen.
async function countRequests() {
  const incoming = await api("GET", "/connections?status=incoming");
  setBadge("connections-tab", incoming.count);
}

// drawRow is one person in a list. Blocked people can't be opened: their
// profile is hidden from you too until you unblock them.
function drawRow(user, actions, openable) {
  const about = make("div", "about");
  about.append(openable ? nameButton(user.name) : make("h3", "", user.name));
  about.append(make("p", "sub", user.headline + " at " + user.company_name));

  const buttons = make("div", "buttons");
  for (const action of actions) buttons.append(makeButton(action, user));

  const row = make("article", "row");
  row.append(make("div", "avatar", initials(user.name)), about, buttons);
  if (openable) opensOnClick(row, user.user_id);
  return row;
}

get("connections-tab").onclick = function () {
  openScreen("connections");
  loadConnections().catch(sayError);
};
get("go-nearby").onclick = () => get("nearby-tab").click();

// ── Someone's profile, in a sheet ───────────────────────────────────────────

// openPerson shows someone's full profile. `distance` is their distance
// label when they were opened from Nearby, and empty elsewhere.
async function openPerson(userId, distance) {
  let profile;
  try {
    profile = await api("GET", "/profile/" + userId);
  } catch (error) {
    // The same words for "blocked you" and "deleted", so a block stays secret.
    return say(error.status === 404 ? "This profile isn't available." : error.message);
  }
  shown = profile;
  shown.distance = distance || "";
  drawSheet();
  if (!get("person").open) get("person").showModal();
}

function drawSheet() {
  const person = shown;
  const status = person.connection_status;

  const words = make("div", "");
  words.append(make("h2", "", person.name), make("p", "sub", person.headline + " at " + person.company_name));
  const head = make("div", "sheet-head");
  head.append(make("div", "avatar big", initials(person.name)), words);

  const parts = [head];
  if (person.distance) parts.push(make("p", "distance", person.distance));
  if (person.bio) parts.push(make("p", "bio", person.bio));
  parts.push(drawChips(person));

  const buttons = make("div", "buttons across");
  for (const action of BUTTONS[status]) buttons.append(makeButton(action, person));
  if (buttons.children.length) parts.push(buttons);

  const more = make("div", "more");
  if (status === "connected") more.append(sheetButton("Remove connection", removeShown));
  more.append(sheetButton("Block", blockShown));
  parts.push(more);

  const body = get("person-body");
  body.replaceChildren(...parts);
  // From Nearby, the avatar wears its distance colour; elsewhere, plain blue.
  const group = DISTANCES.indexOf(person.distance);
  body.className = "sheet-body group-" + (group === -1 ? "none" : group);
}

function sheetButton(text, job) {
  const button = make("button", "link danger", text);
  button.onclick = () => attempt(button, job);
  return button;
}

async function removeShown() {
  const { user_id: id, name } = shown;
  const sure = await ask(
    "Remove " + firstName(name) + "?",
    "You'll no longer be connected. Your chat stays, but neither of you can send new messages, and they won't see your LinkedIn any more.",
    "Remove",
  );
  if (sure) await act("Remove", id, name);
}

async function blockShown() {
  const { user_id: id, name } = shown;
  const sure = await ask(
    "Block " + firstName(name) + "?",
    "They won't see you on Nearby, open your profile or message you, and they won't be told. " +
    "Your chat with them is deleted for both of you, and stays deleted even if you unblock them later.",
    "Block",
  );
  if (sure) await act("Block", id, name);
}

get("person-close").onclick = () => get("person").close();
get("person").onclose = () => { shown = null; };
// A click on the dimmed area around the sheet lands on the <dialog> itself.
get("person").onclick = function (event) {
  if (event.target === get("person")) get("person").close();
};

// ask shows the "Are you sure?" dialog and resolves to true or false.
// Escape and Cancel both count as no.
function ask(title, text, yes) {
  const dialog = get("confirm");
  get("confirm-title").textContent = title;
  get("confirm-text").textContent = text;
  get("confirm-yes").textContent = yes;
  dialog.returnValue = "";
  dialog.showModal();
  return new Promise(function (resolve) {
    dialog.onclose = () => resolve(dialog.returnValue === "yes");
  });
}
get("confirm-yes").onclick = () => get("confirm").close("yes");
get("confirm-no").onclick = () => get("confirm").close();

// ── Chats ───────────────────────────────────────────────────────────────────

const MAX_MESSAGE = 2000;                // characters, the same limit as the server
let chats = [];                          // GET /chats, most recent first
let current = null;                      // the open chat, see openChat
const outbox = new Map();                // client_id → my message the server hasn't confirmed
const touchScreen = matchMedia("(pointer: coarse)").matches;

async function loadChats() {
  chats = (await api("GET", "/chats")).chats;
  drawChats();
}

function drawChats() {
  get("chat-list").replaceChildren(...chats.map(drawChatItem));
  get("chats-empty").hidden = chats.length > 0;
  const unread = chats.reduce((sum, chat) => sum + chat.unread_count, 0);
  setBadge("chats-tab", unread);
  document.title = unread ? "(" + (unread > 99 ? "99+" : unread) + ") Proximate" : "Proximate";
}

function drawChatItem(chat) {
  const last = chat.last_message;
  const top = make("div", "chat-line");
  top.append(make("h3", "", chat.name), make("time", "", shortTime(last.created_at)));
  const bottom = make("div", "chat-line");
  bottom.append(make("p", "preview", (last.sender_id === me ? "You: " : "") + last.body));
  // The server stops counting at 100.
  if (chat.unread_count) bottom.append(make("span", "badge", chat.unread_count >= 100 ? "99+" : String(chat.unread_count)));

  const about = make("div", "about");
  about.append(top, bottom);
  const item = make("button", "chat-item");
  item.classList.toggle("unread", chat.unread_count > 0);
  item.classList.toggle("active", current !== null && current.user.id === chat.user_id);
  item.append(make("div", "avatar", initials(chat.name)), about);
  item.onclick = () => attempt(item, () => openChat({ id: chat.user_id, name: chat.name, headline: chat.headline }));
  return item;
}

get("chats-tab").onclick = function () {
  openScreen("chats");
  loadChats().catch(sayError);
  markRead();
};

// startChat is the Message button: it opens the chat, even an empty one.
async function startChat(user) {
  if (get("person").open) get("person").close();
  openScreen("chats");
  await openChat(user);
}

// newestPage loads the newest 30 messages of a chat, oldest first.
async function newestPage(user) {
  try {
    const page = await api("GET", "/chats/" + user.id + "/messages");
    page.messages.reverse(); // the server sends newest first
    return page;
  } catch (error) {
    if (error.status !== 404) throw error;
    // They blocked you: the chat is gone. Say no more than "not found" would.
    if (current && current.user.id === user.id) closeChat();
    await loadChats();
    throw new Error("This chat isn't available.");
  }
}

// openChat shows a chat, starting from its newest messages.
let openCount = 0; // so a slow reply for an old chat can't replace a newer one
async function openChat(user) {
  const mine = ++openCount;
  const page = await newestPage(user);
  if (mine !== openCount) return;

  current = {
    user: user,
    messages: page.messages,
    hasMore: page.has_more,
    cursor: page.next_cursor,
    connected: page.connected,
    theirReadUpTo: page.their_read_up_to,
    readSent: 0, // the last "read" we sent for this chat
  };
  forgetSaved();
  get("chat").hidden = false;
  drawChatTop();
  drawComposer();
  drawMessages(true);
  drawChats(); // highlights this chat in the list
  get("draft").value = "";
  fitDraft();
  if (!touchScreen) get("draft").focus(); // on phones this would pop the keyboard up
  markRead();
  // A short first page may not fill the box, and then it can never scroll up.
  const box = get("messages");
  if (box.scrollHeight <= box.clientHeight) loadOlder();
}

// refreshChat brings the open chat up to date after reconnecting. It adds
// only what's new, so someone reading older messages isn't moved. The token
// runs out every 15 minutes, so this happens often.
async function refreshChat() {
  const chat = current;
  const page = await newestPage(chat.user);
  if (chat !== current) return;

  const known = new Set(chat.messages.map((m) => m.id));
  const fresh = page.messages.filter((m) => !known.has(m.id));
  const newestKnown = chat.messages.length ? chat.messages[chat.messages.length - 1].id : 0;
  if (fresh.length && page.has_more && fresh[0].id > newestKnown) {
    // More than a page arrived while we were away, so there'd be a gap.
    // Start again from the newest page instead.
    chat.messages = page.messages;
    chat.hasMore = true;
    chat.cursor = page.next_cursor;
  } else {
    chat.messages = chat.messages.concat(fresh).sort((a, b) => a.id - b.id);
  }
  chat.connected = page.connected;
  chat.theirReadUpTo = page.their_read_up_to;
  forgetSaved();
  drawComposer();
  drawMessages(false);
  markRead();
}

// forgetSaved drops outbox messages the server turns out to have saved.
function forgetSaved() {
  for (const message of current.messages) outbox.delete(message.client_id);
}

function closeChat() {
  current = null;
  get("chat").hidden = true;
  drawChats();
}
get("chat-back").onclick = closeChat;
get("chat-who").onclick = () => openPerson(current.user.id);

function drawChatTop() {
  const words = make("div", "");
  words.append(make("h2", "", current.user.name), make("p", "sub", current.user.headline));
  get("chat-who").replaceChildren(make("div", "avatar", initials(current.user.name)), words);
}

// drawComposer shows the message box, or a note when you can't send.
function drawComposer() {
  get("composer").hidden = !current.connected;
  get("counter").hidden = true;
  get("chat-ended").hidden = current.connected;
  if (current.connected) fitDraft();
}

// drawMessages redraws the open chat. It stays at the bottom if you were
// already there (or asked it to), so reading older messages isn't interrupted.
function drawMessages(toBottom) {
  const box = get("messages");
  const atBottom = box.scrollHeight - box.scrollTop - box.clientHeight < 80;
  const waiting = [...outbox.values()].filter((message) => message.to === current.user.id);
  const list = current.messages.concat(waiting);

  const parts = [];
  if (list.length === 0) {
    parts.push(make("p", "chat-start", current.connected
      ? "This is the start of your chat with " + firstName(current.user.name) + "."
      : "No messages."));
  }
  let lastDay = "";
  list.forEach(function (message, i) {
    const day = dayName(message.created_at);
    if (day !== lastDay) parts.push(make("p", "day", day));
    lastDay = day;

    const mine = message.sender_id === me;
    const bubble = make("div", "bubble " + (mine ? "mine" : "theirs"));
    bubble.append(make("span", "text", message.body), make("time", "", clock.format(new Date(message.created_at))));
    parts.push(bubble);

    // Under my messages: "Sending…" and "Not sent" on each one that needs it,
    // and "Sent" or "Read" only under my newest, if nothing came after it.
    if (message.state === "sending") {
      parts.push(make("p", "receipt", "Sending…"));
    } else if (message.state === "failed") {
      parts.push(failedNote(message));
    } else if (mine && i === list.length - 1) {
      parts.push(make("p", "receipt", message.id <= current.theirReadUpTo ? "Read" : "Sent"));
    }
  });
  box.replaceChildren(...parts);
  if (toBottom || atBottom) box.scrollTop = box.scrollHeight;
}

// A message that can't be sent to this person at all says why; any other
// failure can be tried again with the same client_id, so it never doubles.
function failedNote(message) {
  if (message.final) return make("p", "receipt failed", "Not sent. " + message.error);
  const retry = make("button", "receipt failed", "Not sent. Tap to try again.");
  retry.onclick = function () {
    transmit(message);
    drawMessages(false);
  };
  return retry;
}

// Older messages load when you scroll near the top.
let loadingOlder = false;
get("messages").onscroll = function () {
  if (get("messages").scrollTop < 120) loadOlder();
};
async function loadOlder() {
  const chat = current;
  if (!chat || !chat.hasMore || loadingOlder) return;
  loadingOlder = true;
  try {
    const page = await api("GET", "/chats/" + chat.user.id + "/messages?cursor=" + chat.cursor);
    if (chat === current) {
      const box = get("messages");
      const fromBottom = box.scrollHeight - box.scrollTop;
      chat.messages = page.messages.reverse().concat(chat.messages);
      chat.hasMore = page.has_more;
      chat.cursor = page.next_cursor;
      drawMessages(false);
      box.scrollTop = box.scrollHeight - fromBottom; // the same messages stay on screen
    }
  } catch (error) {
    sayError(error);
  }
  loadingOlder = false;
}

// ── Writing and sending ─────────────────────────────────────────────────────

// characters counts like the server does: one emoji or Hindi letter is one.
function characters(text) {
  return Array.from(text.trim()).length;
}

// fitDraft grows the box with the text, and shows a counter near the limit.
function fitDraft() {
  const draft = get("draft");
  draft.style.height = "auto";
  draft.style.height = Math.min(draft.scrollHeight, 160) + "px";
  const left = MAX_MESSAGE - characters(draft.value);
  get("counter").hidden = left > 200;
  get("counter").textContent = left >= 0 ? left + " characters left" : -left + " characters too many";
  get("counter").classList.toggle("over", left < 0);
  get("send").disabled = draft.value.trim() === "" || left < 0;
}
get("draft").oninput = fitDraft;

// On computers Enter sends and Shift+Enter starts a new line. On phones
// Enter is a new line and the button sends. isComposing is true while a
// Hindi or Japanese keyboard is still building a word, so Enter isn't a send.
get("draft").onkeydown = function (event) {
  if (event.key === "Enter" && !event.shiftKey && !event.isComposing && !touchScreen) {
    event.preventDefault();
    sendDraft();
  }
};
get("composer").onsubmit = function (event) {
  event.preventDefault();
  sendDraft();
};

function sendDraft() {
  const body = get("draft").value.trim();
  if (!current || !current.connected || body === "" || characters(body) > MAX_MESSAGE) return;
  const message = {
    client_id: crypto.randomUUID(), // the server uses this to spot a repeat
    to: current.user.id,
    sender_id: me,
    body: body,
    created_at: new Date().toISOString(),
  };
  outbox.set(message.client_id, message);
  get("draft").value = "";
  fitDraft();
  transmit(message);
  drawMessages(true);
}

// transmit sends (or re-sends) a message. If the socket is down, the message
// waits as "Sending…" and goes out as soon as it reconnects.
function transmit(message) {
  message.state = "sending";
  sendFrame({ type: "send", to: message.to, client_id: message.client_id, body: message.body });
}

// ── Read receipts ───────────────────────────────────────────────────────────

// reading is true only while this chat is really in front of you.
function reading() {
  return current !== null && !get("chats").hidden && !get("chat").hidden && document.visibilityState === "visible";
}

// markRead tells the server you've seen the open chat up to their newest message.
function markRead() {
  if (!reading()) return;
  const chat = chats.find((c) => c.user_id === current.user.id);
  if (chat && chat.unread_count) {
    chat.unread_count = 0;
    drawChats();
  }
  const theirs = current.messages.filter((message) => message.sender_id !== me);
  if (theirs.length === 0 || !current.connected) return; // markers freeze after a removal
  const newest = theirs[theirs.length - 1].id;
  if (newest <= current.readSent) return;
  // If the socket is down this is skipped, and the next markRead tries again.
  if (sendFrame({ type: "read", with: current.user.id, up_to: newest })) current.readSent = newest;
}

document.addEventListener("visibilitychange", function () {
  if (document.visibilityState !== "visible") return;
  if (hasProfile) connectSocket(); // a phone may have dropped it while asleep
  markRead();
});

// ── The socket: live messages, receipts and connection changes ─────────────

let socket = null;
let socketReady = false; // open, and the server has accepted our token
let connecting = false;
let retryDelay = 1000;   // doubles after each failed try, up to 30 seconds
let retryTimer = 0;

async function connectSocket() {
  if (socket || connecting) return;
  connecting = true;
  clearTimeout(retryTimer);
  try {
    // The socket checks the token only once, at the start, so get a fresh one.
    await refreshToken();
  } catch (error) {
    connecting = false;
    if (error.status === 401) return location.reload(); // logged out elsewhere
    return reconnectLater();
  }
  const scheme = location.protocol === "https:" ? "wss://" : "ws://";
  const ws = new WebSocket(scheme + location.host + "/ws");
  socket = ws;
  connecting = false;
  ws.onopen = () => ws.send(JSON.stringify({ type: "auth", token: accessToken }));
  ws.onmessage = (frame) => onEvent(JSON.parse(frame.data));
  ws.onclose = function (event) {
    socket = null;
    socketReady = false;
    // 4002: the token ran out. 4003: we fell behind. Both mean "come
    // straight back". Anything else (a restart, lost signal) waits a little.
    if (event.code === 4002 || event.code === 4003) connectSocket();
    else reconnectLater();
  };
}

function reconnectLater() {
  retryTimer = setTimeout(connectSocket, retryDelay);
  retryDelay = Math.min(retryDelay * 2, 30000);
}

// sendFrame sends only on a ready socket, and says whether it did. Nothing
// is lost: sends wait in the outbox, and reads are tried again later.
function sendFrame(frame) {
  if (!socketReady) return false;
  socket.send(JSON.stringify(frame));
  return true;
}

function onEvent(event) {
  switch (event.type) {
    case "ready":
      socketReady = true;
      retryDelay = 1000;
      for (const message of outbox.values()) {
        if (message.state === "sending") transmit(message);
      }
      catchUp().catch(sayError);
      break;
    case "sent":      // my message is saved
      outbox.delete(event.message.client_id);
      addMessage(event.with, event.message);
      break;
    case "message":   // a new message, from them or from my other device
      addMessage(event.with, event.message);
      break;
    case "read":
      readUpdate(event);
      break;
    case "connection":
      // Our own actions come back here too, already handled: skip those.
      if (statuses[event.with] !== event.status) statusChanged(event.with, event.status).catch(sayError);
      break;
    case "error":
      sendFailed(event);
      break;
  }
}

// catchUp runs after every (re)connect: nothing is delivered while the socket
// is down, so reload whatever could have changed.
async function catchUp() {
  const jobs = [loadChats(), countRequests()];
  if (current) jobs.push(refreshChat());
  if (!get("connections").hidden) jobs.push(loadConnections());
  await Promise.all(jobs);
}

function addMessage(withId, message) {
  const chat = chats.find((c) => c.user_id === withId);
  if (!chat) {
    loadChats().catch(sayError); // a brand new chat: the list needs their name
  } else if (message.id > chat.last_message.id) {
    chat.last_message = message;
    if (message.sender_id !== me) chat.unread_count = Math.min(chat.unread_count + 1, 100);
    chats.sort((a, b) => b.last_message.id - a.last_message.id);
    drawChats();
  }

  if (current && current.user.id === withId && !current.messages.some((m) => m.id === message.id)) {
    current.messages.push(message);
    current.messages.sort((a, b) => a.id - b.id);
    drawMessages(message.sender_id === me);
  }
  markRead();
}

function readUpdate(event) {
  if (event.user_id === me) {
    // I read this chat on another device.
    const chat = chats.find((c) => c.user_id === event.with);
    if (chat) {
      chat.unread_count = 0;
      drawChats();
    }
  } else if (current && current.user.id === event.with) {
    current.theirReadUpTo = Math.max(current.theirReadUpTo, event.up_to);
    drawMessages(false);
  }
}

// These two mean the message can never go to this person, so don't offer a retry.
const CANT_SEND = ["you can only message your connections", "user not found"];

function sendFailed(event) {
  const message = outbox.get(event.client_id);
  if (!message) return say(event.error[0].toUpperCase() + event.error.slice(1) + ".");
  message.state = "failed";
  message.final = CANT_SEND.includes(event.error);
  message.error = event.error[0].toUpperCase() + event.error.slice(1) + ".";
  if (current && current.user.id === message.to) {
    drawMessages(false);
    // Find out what changed: a removal hides the box, a block closes the chat.
    if (message.final) refreshChat().catch(sayError);
  }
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
  me = profile.user_id;

  const form = get("profile-form");
  for (const field of PROFILE_FIELDS) form.elements[field].value = profile[field] || "";
  form.elements.skills.value = (profile.skills || []).join(", ");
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
    if (isNew) {
      openScreen("nearby");
      goLive();
    }
  });
};

get("you-tab").onclick = function () {
  openScreen("you");
  Promise.all([loadVisibility(), loadBlocked()]).catch(sayError);
};

async function loadVisibility() {
  get("visible").checked = (await api("GET", "/visibility")).visible;
}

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

async function loadBlocked() {
  const blocked = await api("GET", "/connections?status=blocked");
  get("blocked-list").replaceChildren(...blocked.users.map((user) => drawRow(user, ["Unblock"], false)));
  get("blocked-box").hidden = blocked.count === 0;
}

// The theme follows the device until someone ticks or unticks this.
get("dark").checked = document.documentElement.dataset.theme === "dark";
get("dark").onchange = function () {
  const theme = get("dark").checked ? "dark" : "light";
  document.documentElement.dataset.theme = theme;
  localStorage.setItem("theme", theme);
};

// ── Go ──────────────────────────────────────────────────────────────────────

chooseDistance(1000);
drawRadar(get("radar"), []);
drawRadar(get("login-radar"), [0, 1, 1, 2, 2, 3, 3, 3, 4, 4, 4]); // decoration
start();