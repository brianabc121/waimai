// What the site's outermost page needs to know of the video on its way without
// loading all that sends it (App.vue): that there is one, and how many cards
// of it are on the page. The pill at the bottom stays away while one is.
import { ref } from 'vue'
export const videoOn = ref(false)
export const shownCards = ref(0)
