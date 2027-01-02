package localsignin

// The look of the pages: the colours and the shape of the RunOS Console. The Console is dark only;
// a browser that asks for light pages gets light ones. All of it is in the page itself, because the
// content policy allows no file, no font, no picture and no script.

const pageStyle = `
:root{--bg:#111;--card:#19191a;--line:#212121;--text:#fff;--quiet:#a0a0a0;--good:#22c55e;--bad:#f87171}
@media (prefers-color-scheme:light){:root{--bg:#f4f4f5;--card:#fff;--line:#dcdce0;--text:#111;--quiet:#55555c;--good:#15803d;--bad:#b91c1c}}
*{box-sizing:border-box}
body{margin:0 auto;max-width:30rem;padding:max(1rem,calc(50vh - 17rem)) 1rem 1rem;background:var(--bg);color:var(--text);font:1rem/1.5 Figtree,ui-sans-serif,system-ui,sans-serif;text-align:center}
header{display:flex;align-items:center;justify-content:center;gap:.6rem;margin-bottom:2rem;font-size:1.6rem;font-weight:600}
header svg{width:3rem;height:3rem;padding:.3rem;border-radius:.6rem;background:#111}
main{display:flex;flex-direction:column;align-items:center;justify-content:center;min-height:20rem;padding:2rem;background:var(--card);border:1px solid var(--line);border-radius:.5rem}
main svg{width:4rem;height:4rem;fill:none;stroke:currentColor;stroke-width:2;stroke-linecap:round;stroke-linejoin:round}
.good{color:var(--good)}.bad{color:var(--bad)}.quiet{color:var(--quiet)}
h1{margin:1rem 0 .5rem;font-size:1.5rem;line-height:1.3}
p{margin:0;color:var(--quiet)}
footer{margin-top:1rem;font-size:.875rem;color:var(--quiet)}
`

// logoMark is the RunOS mark: two ribbons, and the same two hooks turned by a quarter.
const logoMark = `<svg viewBox="96 96 832 832" aria-hidden="true"><defs>` +
	`<linearGradient id="sky" gradientUnits="userSpaceOnUse" x1="160" y1="644" x2="290" y2="364"><stop stop-color="#47ceff"/><stop offset="1" stop-color="#0f9fff"/></linearGradient>` +
	`<path id="hook" fill="none" stroke-width="104" d="M337 345 207 475A121 121 0 0 0 379 647"/>` +
	`<path id="ribbon" d="M155 663A173 173 0 0 0 415 683L683 414A173 173 0 0 1 869 361A173 173 0 0 0 609 341L341 610A173 173 0 0 1 155 663Z"/></defs>` +
	`<g stroke="#80b6ff"><use href="#hook"/><use href="#hook" transform="rotate(180 512 512)"/></g>` +
	`<g stroke="url(#sky)"><use href="#hook" transform="rotate(90 512 512)"/><use href="#hook" transform="rotate(270 512 512)"/></g>` +
	`<use href="#ribbon" fill="#2676ff" transform="rotate(90 512 512)"/><use href="#ribbon" fill="#d8f5ff"/></svg>`

// The signs above the heading.
const (
	signGood = `<svg class="good" viewBox="0 0 24 24" aria-hidden="true"><circle cx="12" cy="12" r="10"/><path d="m8.5 12.5 2.5 2.5 5-5.5"/></svg>`
	signNo   = `<svg class="quiet" viewBox="0 0 24 24" aria-hidden="true"><circle cx="12" cy="12" r="10"/><path d="m15 9-6 6M9 9l6 6"/></svg>`
	signBad  = `<svg class="bad" viewBox="0 0 24 24" aria-hidden="true"><circle cx="12" cy="12" r="10"/><path d="M12 7v6M12 16.5v.01"/></svg>`
	signWait = `<svg class="quiet" viewBox="0 0 24 24" aria-hidden="true"><circle cx="12" cy="12" r="10"/><path d="M12 7v5l3 2"/></svg>`
)
