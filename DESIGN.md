# Product matching design

A price comparison is useful only when both offers refer to the same purchasable variant. The private catalogue supplies the reference. A public store can copy one barcode across every size or attach a valid barcode to the wrong product. This makes the evidence needed for a connection stricter than the evidence needed to put a candidate in front of a reviewer.

## Listing and match identity

A listing has a composite identity `(StoreID, Code, SubCode)` within its private or public environment. All three are strings. An empty subcode and leading zeros are meaningful, and a seller code is scoped to its store. A match links two such identities, so offers for different sizes, or offers from different stores, stay distinct.
