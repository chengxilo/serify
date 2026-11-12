# Serify for VS Code

Syntax highlighting for serify suites: `.serify` files and the `.serify` file
that makes a directory a suite.

Install it from a checkout:

```sh
cd editors/vscode
npx @vscode/vsce package     # writes serify-0.1.0.vsix
code --install-extension serify-0.1.0.vsix
```

To work on the grammar, open this directory in VS Code and press F5: a second
window starts with the extension loaded.

`syntaxes/serify.tmLanguage.json` is a plain TextMate grammar, so Shiki,
Sublime Text and other TextMate-based highlighters can use it as it is. Errors
still come from `serify validate`; a language server is planned.
