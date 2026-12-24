// What the site's outermost page needs to know of the video on its way without
// loading all that sends it (App.vue): that there is one, and how many cards
// of it are on the page. The pill at the bottom stays away while one is.
import { ref } from 'vue'
export const videoOn = ref(false)
// a video on its way into a chat (chatSend.ts)
export const chatVideoOn = ref(false)
export const shownCards = ref(0)
// one more each time the video of a post written already moves on: the pages
// that show the post read it again
export const videoMoved = ref(0)
