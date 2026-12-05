// hls.js publishes the light build (no subtitles, alternate audio or DRM, which lessons
// do not use) without its own types; its API is the full build's.
declare module 'hls.js/light' {
  export * from 'hls.js'
  export { default } from 'hls.js'
}
