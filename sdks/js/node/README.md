# @trcjs/node

Captures the errors of your Node application with Trace.

## Installation

```sh
npm install @trcjs/node
```

## Usage

```ts
import { trace } from '@trcjs/node'

trace.init({ endpoint: '...', ingestKey: '...' })

try {
  await chargeCard()
} catch (error) {
  trace.captureException(error)
}
```

Uncaught exceptions and unhandled promise rejections are sent automatically. With Express, also use [`@trcjs/express`](https://github.com/joansgarcia/trace/tree/main/sdks/js/express).

## Source maps

If Node runs generated code (compiled TypeScript, a bundle or minified code), start it with `--enable-source-maps` so that stack traces reach Trace with the original file and line, and with the original function name when Node can resolve it:

```sh
node --enable-source-maps dist/server.js
```

If you do not control the start command, use the environment variable:

```sh
NODE_OPTIONS=--enable-source-maps npm start
```

This is how the frame of a synchronous call in a minified bundle changes:

| Without the flag        | With the flag                  |
| ----------------------- | ------------------------------ |
| `e` at `dist/main.js:1` | `chargeCard` at `src/pay.ts:9` |

You do not need it if Node runs your source directly, whether JavaScript or uncompiled TypeScript (`node src/server.ts`).

### Requirements

- **Generate the source maps** when you compile: `"sourceMap": true` in `tsconfig.json`, or the equivalent option of your bundler.
- **Deploy the `.map` files next to the JavaScript**. Node reads them from disk; if one is missing, its frames stay as generated.
- **Do not replace `Error.prepareStackTrace`** without calling the original function: it can prevent Node from applying the source maps.
- **Do not minify identifiers** in server bundles. Even with the flag, Node can keep the minified function name in frames after an `await`, in methods and in callbacks. Minifying whitespace and syntax is fine.

### What changes in Trace

- **Grouping**: the Group Key uses the function and file of each frame. Without source maps, minified names can change with every Release and split one Issue into several; the names that Node cannot resolve still can with the flag on. When you turn the flag on in an application that already sends Events, its errors may create new Issues; the existing ones are not modified.
- **In-app frames**: dependencies included in the bundle recover their `node_modules` path and no longer count as your application's code. The opposite can happen with a dependency that ships its own source maps: if they point to paths such as `webpack://dep/src/index.ts`, its frames count as your application's code. Exclude them with `inAppExclude: ['webpack://dep/']` in `trace.init`.

Node applies the source maps when `error.stack` is read, which adds latency. Keep it in mind if your application reads it very often. See the [Node documentation](https://nodejs.org/api/cli.html#--enable-source-maps) for details.
