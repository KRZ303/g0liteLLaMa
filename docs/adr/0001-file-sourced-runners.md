# Keep file-sourced runner definitions in the service file

Operators need to recover declared runners on a fresh service and edit them from the web UI.
The file owns those runner definitions. Saving an unlocked runner updates its entry in that file.
Other settings seed the workbench's ordinary storage, so a restart preserves later operator choices.
