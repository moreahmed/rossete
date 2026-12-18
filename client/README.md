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
npx sv@1.10.1 create --template minimal --types ts --add prettier eslint playwright="demo:no" tailwindcss="plugins:none" enhanced-img ai-tools="ide:opencode,vscode+tools:mcp,svelte-code-writer,svelte-core-bestpractices,svelte-file-editor+mcpSetup:remote+agentsMd:yes+optInSkills:none" --install npm client
```

## Adding features

Add features to your project with `sv add`:

```sh
npx sv add
```

For example, to add Tailwind CSS:

```sh
npx sv add tailwindcss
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

## ROS-001 account administration

The protected `/admin/accounts` route is available to platform administrators and uses
the Go API in `../server` as its backend.

- `ROSSETE_API_URL` (default `http://127.0.0.1:8080`) configures the backend origin;
  see `.env.example`.
- Authentication uses the session cookie `rossete_token`, whose value is the bearer
  token forwarded by SvelteKit server loads and the same-origin `/api/*` proxy.
- For local development run the Go server (default admin token `admin-token`, regular
  user token `user-token`) and set the cookie in the browser:
  `document.cookie = 'rossete_token=admin-token; path=/'`.
- Authorization is verified against the backend on every SSR load; the navigation entry
  and actions render only from that server-provided capability check.
- `npm run test:e2e` starts both the Go server and the SvelteKit preview server.
