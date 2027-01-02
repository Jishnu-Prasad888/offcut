// What scenes get as THREE. Built into internal/scene/three.js by `npm run three`.
export * from 'three'
export { RoomEnvironment } from 'three/examples/jsm/environments/RoomEnvironment.js'
export { RoundedBoxGeometry } from 'three/examples/jsm/geometries/RoundedBoxGeometry.js'
export { TextGeometry } from 'three/examples/jsm/geometries/TextGeometry.js'
import { Font } from 'three/examples/jsm/loaders/FontLoader.js'
import { TTFLoader } from 'three/examples/jsm/loaders/TTFLoader.js'
export const solidFont = (b) => new Font(new TTFLoader().parse(b))
