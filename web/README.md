# sv

Everything you need to build a Svelte project, powered by [`sv`](https://github.com/sveltejs/cli).

## Creating a project

If you're seeing this, you've probably already done this step. Congrats!

```sh
# create a new project
npx sv create my-app
```

To recreate this project with the same configuration:

```sh
# recreate this project
npx sv@0.17.0 create --template minimal --types ts --no-install frontend
```

## Developing

Once you've created a project and installed dependencies with `npm install` (or `pnpm install` or `yarn`), start a development server:

```sh
npm run dev

# or start the server and open the app in a new browser tab
npm run dev -- --open
```

## Building

To create a production version of your app:

```sh
npm run build
```

You can preview the production build with `npm run preview`.

> To deploy your app, you may need to install an [adapter](https://svelte.dev/docs/kit/adapters) for your target environment.

## Mobile receipt review

Run the synthetic mobile Playwright tests from `web/` with Chromium installed.

```sh
npx playwright install chromium
npm run test:e2e -- --config playwright.review.config.ts
```

The tests intercept the API and use a long receipt with three generated photos. The local Vite server needs no database, uploads, credentials, or inference endpoint. Attach `mobile-edit.png` and `mobile-photos.png` from the first test's directory under `test-results/` to the PR.

Playwright exercises pinch and pan with Chromium touch events and sets document scroll positions directly to test tab restoration. The component test checks that the photo viewer leaves unzoomed one-finger movement uncanceled.

For physical-device review, repeat the flow in iOS Safari and Android Chrome. Scroll through a long receipt with one finger, pinch a selected photo, then drag it and switch tabs twice. Check that the page stays put during panning, the tabs and reset control stay reachable, and scrolling works again after reset. Repeat with the keyboard open while editing midway through the receipt to check tab placement and scroll restoration as the keyboard closes.
