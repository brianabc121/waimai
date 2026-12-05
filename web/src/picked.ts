// What the map of an address gives back once a spot is confirmed.
import type { Region } from './maps'

// name and address: the place's name and its street address (address '' for
// the pin's own street); region: the country and region at the point, in
// English, when it was asked for; place_id: Google's id of the place picked,
// '' for a spot pinned by hand.
export interface Picked { lat: number; lng: number; name: string; address: string; region?: Region | null; place_id?: string }
