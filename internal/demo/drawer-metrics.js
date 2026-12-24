// Deliberately broken version of the storefront, used only in the demo.
function recalcStickySummary() {
  const summary = document.querySelector('#summary');
  const end = performance.now() + 112;
  let i = 0;
  while (performance.now() < end) {
    summary.style.paddingLeft = (30 + i++ % 2) + 'px';
    void summary.offsetHeight;
  }
  summary.style.paddingLeft = '';
}

document.querySelector('#buy').addEventListener('click', () => {
  const state = document.body.classList;
  setTimeout(() => {
    state.add('flash');
    setTimeout(() => state.remove('flash'), 74);
  }, 540);
  setTimeout(() => state.add('jump'), 800);
  setTimeout(recalcStickySummary, 1040);
  setTimeout(() => state.remove('jump'), 1390);
});
