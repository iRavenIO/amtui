package main

// macOS cannot capture what the speakers play (or loop the mic into them)
// without a virtual audio device, so the visualizer and karaoke are off.
var audioUnavailable = "not available on macOS (it needs a virtual audio device to capture the sound)"

const notSignedIn = "The Music app is not signed in to Apple Music. Open Music, sign in, then run amtui again"
