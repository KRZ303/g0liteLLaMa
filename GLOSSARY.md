# g0liteLLaMa runners

A single workbench can host several runners and serve requests through a selected runner for each role.

## Language

**Runner**:
A named instance of an inference runtime with its own model and launch settings. A runner can exist while stopped.

**File-sourced runner**:
A runner whose saved definition belongs to the service configuration file. An operator can unlock it to edit that definition.

**Seed setting**:
An initial value supplied by the service configuration. Subsequent changes follow the workbench's ordinary persistence rules.

**Role route**:
The selection of a runner to serve the workbench endpoint for a role, such as embedding.
_Avoid_: Default model

**Autostart**:
A runner setting that determines whether the workbench starts the runner when the service starts.

**Restart policy**:
A runner setting that determines whether the workbench restarts a process after it fails.
