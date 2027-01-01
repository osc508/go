# Changelog

The protocol is a draft, so expect breaking changes in 0.x releases.

## [0.5.1](https://github.com/osc508/go/releases/tag/v0.5.1) - 2027-01-01

- `Orientation` on an element says that it runs another way than is usual for its role, such as `OrientationVertical` on a slider that goes up and down. It tells people which arrow keys to press. `Format` writes it as `orientation=vertical`. It needs a terminal that follows draft 0.3.28, and others ignore it.

## [0.5.0](https://github.com/osc508/go/releases/tag/v0.5.0) - 2026-12-31

- **Breaking:** `Hidden` on an element is gone, and the spec no longer has it. Leave the element out of the tree instead, which does the same and sends less.
- `Element.ConnectList` connects a text field to the list that it filters, and says where the focus belongs: on the field while the user types, and on an item once they've gone to it. Programs did this by hand before, and it's easy to get wrong.
- `HasPopup` on an element says that it opens a menu, listbox, tree, grid or dialog, such as `PopupMenu` on a button that opens a menu. Without it, screen readers don't say that there's a menu. `Format` writes it as `has_popup=menu`. It needs a terminal that follows the next draft of the spec, and others ignore it.
- `OneLine` makes text one line for a label: it takes out colors and other escape sequences, box drawing, spinners and the spaces that line things up. `SplitText` splits text that's too long for one label or announcement, at line ends or spaces, where it would be cut off otherwise. Neither happens by itself, because indentation means something in code.
- `Caret` describes a caret, without giving its place twice. `SelectionFromBytes` and `Selection.Bytes` convert between code points, which the protocol counts in, and indexes into a Go string.
- The documentation says which roles can be required and disabled, and that "mixed" is only for check boxes and menu items that work like them.

## [0.4.1](https://github.com/osc508/go/releases/tag/v0.4.1) - 2026-12-31

- `Hidden` on an element keeps it, and everything inside it, from screen readers. Leaving the element out does the same and sends less, so use it only where that's hard.
- `Bounds.Clip` cuts bounds to the screen or a pane, and gives `nil` if nothing of them is left. `Bounds.Union` is the smallest rectangle around two. Programs did this by hand before.
- An empty `RoleStatus` without a label or children now sends an empty value, as the other libraries do. Tests that compare `Format`'s output may need updating.

## [0.4.0](https://github.com/osc508/go/releases/tag/v0.4.0) - 2026-12-29

- **Update this together with your terminal.** The terminal now gives each session a key, and ignores sequences that don't repeat it. The library does that for you, and your code doesn't change. Programs built with earlier versions are read as plain text in terminals that follow this draft, and this version still works in terminals from before it.
- **Security:** Text printed in the terminal could give a screen reader a false description of the screen. It couldn't run commands. Update Ectoplasm, and update fzf, lazygit and OpenCode at the same time, or they'll be read as plain text.

It follows [draft 0.3.25 of the spec](https://osc508.github.io/specification/0.3.25/).

## [0.3.0](https://github.com/osc508/go/releases/tag/v0.3.0) - 2026-12-29

- **Breaking:** `Protected` on an element is now `Secret`, and so is the field that's sent and the word `Format` writes. A terminal that only knows `protected` presents the field as an ordinary one, but its value still isn't sent.
- **Breaking:** the active descendant is sent as `active_descendant` instead of `active`, and the selection as `selection` instead of `sel`. Your code doesn't change, but a terminal that only knows the old names ignores the new ones.
- **Breaking:** `Role`, `ActionName`, `Live`, `Priority` and `Presentation` are numbers instead of strings, so a misspelled one doesn't compile. If you only use the constants, your code doesn't change. If you use text, such as `Role: "listbox"`, change it to the constant, such as `RoleListbox`. An element without a role has `RoleGeneric`, so compare with that instead of `""`. `String` gives you the name.

It follows [draft 0.3.22 of the spec](https://osc508.github.io/specification/0.3.22/).

## [0.2.0](https://github.com/osc508/go/releases/tag/v0.2.0) - 2026-12-26

- **Breaking:** `ErrDuplicateKey` is gone. Nothing has returned it since 0.1.1.
- A region of more than 65535 rows isn't sent, because terminals ignore it.
- The error messages have the same wording as the other libraries.

It follows [draft 0.3.19 of the spec](https://osc508.github.io/specification/0.3.19/).

## [0.1.3](https://github.com/osc508/go/releases/tag/v0.1.3) - 2026-12-23

- A terminal that asked again about the same rejected update was counted each time, so after a few retries your program could end up sending its whole tree every time. It counts once now.
- `Client.Clear` is new. It says that there's no tree right now, such as on a screen your program can't describe yet, without ending the session.
- Regions without rows and cursors outside the region aren't sent.
- Actions with invalid text or negative offsets are ignored, instead of being passed on.
- `Format` writes the tree as it's sent, and includes `num` and empty fields. Tests that compare its output may need updating.
- A request for a tree with an empty reason is no longer ignored.
- Actions for ids that no element can have are ignored.

It follows [draft 0.3.18 of the spec](https://osc508.github.io/specification/0.3.18/).

## [0.1.2](https://github.com/osc508/go/releases/tag/v0.1.2) - 2026-12-22

- A combobox that only opens a menu no longer sends an empty value, so terminals don't take it for a text field.
- If your program has a combobox that the user types in, give it a `Selection` or offer `ActionSetValue`. Without one of those, an empty one looks like it only opens a menu.

## [0.1.1](https://github.com/osc508/go/releases/tag/v0.1.1) - 2026-12-22

- Two elements with the same key are no longer an error. The second one is named after its place in the tree, so the rest of the tree still gets through. `ErrDuplicateKey` is deprecated.
- The client no longer decides that the terminal doesn't support OSC 508 when a reply to someone else's request arrives first.
- `Suspend` and `Close` wait for every reply that's still to come, so none of them end up in the shell.
- Numbers that terminals refuse are left out, such as NaN and negative positions.
- Empty text fields now say that they're empty.
- Text that a screen reader or agent puts in a field no longer has control characters in it. Line breaks and tabs stay if the field is multiline.

It follows [draft 0.3.13 of the spec](https://osc508.github.io/specification/0.3.13/).

## [0.1.0](https://github.com/osc508/go/releases/tag/v0.1.0) - 2026-12-22

The first release. It follows [draft 0.3.12 of the spec](https://osc508.github.io/specification/0.3.12/).
