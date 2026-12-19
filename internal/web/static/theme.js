// Runs before the page is drawn, so the wrong theme never flashes.
// Until someone picks a theme, the page follows their device.
const savedTheme = localStorage.getItem("theme");
const deviceIsDark = matchMedia("(prefers-color-scheme: dark)").matches;
document.documentElement.dataset.theme = savedTheme || (deviceIsDark ? "dark" : "light");