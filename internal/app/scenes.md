# Writing scenes
A scene is a graphic written in JavaScript instead of SVG. It can use a 2D canvas, GLSL shaders, three.js, letters that
move one by one, particles, and the project's own footage as pictures. The preview and the export run the same code.

    offcut graphic - --at 0 --for 4 title="NORTH" clip=m2@3.5 <<'JS'
    // {{title|BEYOND}} {{accent|#ff5a1f}} {{clip|media:}} {{amount|1|0..2}}
    finish({ blur: 10, bloom: 0.4, grain: 0.2, vignette: 0.4 })
    const back = shader(`uniform sampler2D img; uniform vec3 tint; uniform float k;
      vec4 image(vec2 uv){ vec2 u = uv + k*.02*vec2(noise(uv*4.+time), noise(uv*4.-time)); vec3 c = texture(img,u).rgb;
        return vec4(mix(c, tint*dot(c,vec3(.33)), .35), 1.); }`)
    const word = type(v.title, { font: 'anton', size: 420, width: W * 0.85, fit: true })
    function draw(t) {
      if (footage.clip) ctx.drawImage(back({ img: footage.clip, tint: v.accent, k: v.amount }), 0, 0, W, H)
      word.draw((g, i) => { const p = at(t, i * 0.05, 0.7 + i * 0.05, 'expoOut'); return { y: (1 - p) * 420, mask: true } })
    }
    JS

The code above `draw` runs once (`await` works there). `draw(t)` runs for every frame, t in seconds from the clip's start.
**Draw everything from t alone.** Frames are drawn out of order and more than once, so never add up state between calls.
Math.random gives the same numbers each time. There is no network, no page and no clock.

## Fields
Put them in a comment. They become controls for the person, and `v.name` in the code:
`{{title|Words}}` text, `{{accent|#ff5a1f}}` colour, `{{count|12}}` number, `{{amount|1|0..2}}` slider, `{{clip|media:}}` footage.
For footage that is only shown small, such as one card of many, write `{{clip|media:small}}`: it is read at less than half size and draws much faster.
Make every word, main colour and shot a field. Footage is set as `clip=m2`, `clip=m2@3.5` (start 3.5 s in) or
`clip=m2@3.5*0.5` (at half speed). It plays by itself; read the current picture from `footage.clip` (null if not chosen).

## What the code can use
- `W`, `H`: the frame. The short side is always 1080. `end`: seconds on screen. `fps`. `v`: the fields.
- `ctx`: 2D canvas, cleared before each frame. Undrawn parts are see-through, so a scene can sit over video.
- Time: `at(t, from, to, ease)` gives 0 to 1. `keys(t, [0, 1], [1, 5], [3, 2, 'expo'])` goes through values (numbers or lists).
  Eases: linear smooth in out inOut expoIn expoOut expo back spring bounce, or `ease.bezier(x1, y1, x2, y2)`.
- `mix(a, b, p)`, `clamp(x, lo, hi)`, `rand(i, j)` 0 to 1, `wander(x, seed)` smooth -1 to 1, `blend('#a', '#b', p)`, `TAU`.
- `type(text, { font, size, x, y, align, width, fit, track, leading, color })` lays out words. `width` wraps them, and with
  `fit: true` shrinks them instead. `.draw((g, i, n) => how, ctx)` moves each letter, `.drawWords(...)` each word. `how` may have
  x y rot skew scale sx sy alpha blur color stroke strokeColor fill ch, and `mask: true` to clip to the line so letters rise out of
  nothing. Return false to skip. `.letters .words .lines .width .height .size` are there too; each has x y w h cx cy line word.
- `cover(image, x, y, w, h, { zoom, px, py, radius, alpha, filter, ctx })` draws a picture to fill a box.
- `layer(w, h)` is a second 2D canvas; `.clear()` empties it and `.canvas` is its picture. `round(ctx, x, y, w, h, r)` is a path.
- `shader(glsl, { w, h })` gives a function that draws it: `s({ name: value })`. Write `vec4 image(vec2 uv)`, uv from the
  bottom left. Values: numbers, lists, '#rrggbb' for vec3, or a canvas or footage for sampler2D. Ready: `res time hash noise fbm rot hsv palette`.
- `stage({ fov, studio, exposure, shadows, lights })` is a 3D world (three.js, also as `THREE`) in the same units, centre 0,0, y up:
  at z = 0 the view is W by H. It has `scene camera renderer far light`, `render()` which returns a picture to draw on ctx,
  `await text(words, { font, size, depth, metal, rough, coat, color, track })` with `.letters` (each has `home`) and `.width`,
  and `card(w, h, { radius, bend, detail })` whose `.show(image)` puts footage on it.
- `finish({ blur, bloom, bloomFrom, grain, vignette, split, exposure })` treats the finished picture. `blur` is how many
  moments each frame averages for motion blur: 8 to 12 for fast moves, 1 for none. It shows when paused and in the export.

## Making it good
- One idea per scene. Move the camera all the time, a little. Nothing should ever stop dead or start from standstill together.
- Enter fast and settle slowly: 'expoOut', 0.5 to 1 s, each letter or card 0.02 to 0.07 s after the last. Leave with 'expoIn', faster.
- Cut on movement: let a scene end mid-move and the next begin mid-move in the same direction.
- Real depth: things near, things far, light that travels. Keep bloom under 0.6 and grain under 0.35.
- Two fonts and three colours at most. Big type is better than more type.
- Time it to the music: `offcut beats <clip>` lists the beats.
- Look before you call it done: `offcut sheet --at 0.2,0.6,1,2,3.8`. A mistake in the code is reported with its line.
- Ready-made ones are good starting points: `offcut graphics --code video-wall` prints the code.
