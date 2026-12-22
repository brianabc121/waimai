// The platform's own layers of a template's page (<HmPage> puts them after
// the template's layout: the item page, the choices sheet, the cart sheet,
// the address book, the outlets, the customer's tabs). What breaks in them
// is the platform's fault, not the template's: it is said in the console and
// goes no further, so that the template is not sent back to classic and the
// break not counted against it (the watch blocks a template more than 1% of
// whose opens broke; review 21f1e0c F15-14).
import { defineComponent, onErrorCaptured } from 'vue'

export default defineComponent({
  name: 'HmPlatformParts',
  setup(_, { slots }) {
    onErrorCaptured((e, _from, info) => {
      console.error('store page: one of the platform\'s own parts broke', info, e)
      return false
    })
    return () => slots.default?.()
  },
})
