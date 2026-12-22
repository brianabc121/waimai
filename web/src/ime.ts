// The key press that belongs to an input method (the Enter that picks a Chinese word): isComposing, or key code
// 229. Safari ends the composition before the keydown arrives, so isComposing alone is already false there and the
// Enter would send a half-typed box (review R11 F17-3).
export const imeKey = (e: Pick<KeyboardEvent, 'isComposing' | 'keyCode'>): boolean => e.isComposing || e.keyCode === 229
