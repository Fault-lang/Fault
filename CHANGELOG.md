### Current Status (12/8/2026)
Performance and correctness improvements across the compiler and result formatting. Added benchmarks and a benchmark compile check to CI/CD. Consolidated pre-scan logic into a dedicated LLVM pre-scan pass, removing duplication from the generator. Result formatting was refactored to reduce noise and fix display bugs, with expanded tests for the scenario log. Removed unnecessary `deepcopy` from rules and replaced several `fmt.Sprintf` calls for speed. SMT generation now defaults to a faster/simpler solver logic, `strictOr` was simplified, and the linearity check was moved to the listener to cover the full spec. Fixed a bug with `scaledDeltas`. Bugs in `nmt`/`nft` temporal assertions and `isAssume` were fixed and deduplicated logic in asserts was refactored and optimized to use counts, eliminating a hidden bug. Fixed propagation of the `__compound__` sentinel through binary terms in Z3 model parsing (#97). Added error handling to prevent calling unfuncs and detection of misusing reserved keywords with clearer error messaging. `compiler.validate()` now accepts assertions as runnable content and returns a clean error (#93). Test infrastructure improvements: `~/.faultrc` is now loaded in execute/runner tests, stale fixtures were updated (#95), and additional program synthesis test coverage was added.

### History
#### (10/6/2026)
Added `::inconsistent` annotations implementing Belnap four-valued paraconsistent logic (#91). Annotating a variable with `x::inconsistent{ true-when ..., false-when ... }` attaches a four-valued evidence layer (`true`, `false`, `both`, `neither`) computed per round from weighted evidence rules. The boolean projection (`_resolved`) feeds back into the rest of the model. `assert`/`assume` statements accept `both` and `neither` as RHS literals when the LHS is `INCONSISTENT`-typed, and all temporal modifiers (`always`, `eventually`, `eventually-always`, `nmt`, `nft`) apply. Annotations can be chained — an `INCONSISTENT`-typed variable may serve as evidence in another annotation, with topological sort enforcing emission order and cycle detection as a compile-time error. Redeclaring an annotation target emits a warning and keeps the later declaration. The TUI displays per-round Belnap states with docstring labels and callouts for `both` (contradictory evidence) and `neither` (no evidence).

#### (9/5/2026)
Result rendering is now spec-type aware: output is split by spec kind (boolean-logic, temporal, synthesis) and filtered to variables referenced by violated assertions/assumptions. Fixes string-rule visibility bug (#80). `CollectAssertVars` extracted from `execute` and `generator/scenario` into the `ast` package to eliminate duplication.

#### (8/17/2026)
Renamed `func{}` to `sfunc{}` in state chart bodies to make the distinction between state functions and flow functions explicit at the syntax level.

#### (8/7/2026)
Added support for multiple flows and complex clock assertions. Improved result output format with structured JSON (non-JSON output redirected to stderr to keep stdout clean). Fixed nested import path resolution and a bug in `fault update`. Various stability and correctness improvements across the SMT generation, type checker, and grammar.

#### (6/23/2026)
The command line was refactored into a modular structure with configuration now loaded from a file. Added a built-in Fault linter that runs through the preprocess stage, a version checker and auto-updater. First draft of templating (expermential) Various fixes for program synthesis. Error messages were improved with column/line info and richer parse error output. The no-solver fallback that silently dumped SMT output has been removed — Fault now returns a clear error when `SOLVERCMD`/`SOLVERARG` are not set.

#### (6/5/2026)
Program synthesis support added: writeset analysis, updated grammar/listener/type checker, SMT generation wired to a runner. Replaced `start` blocks with `run` blocks and removed the `for N run{}` construction. Language additions include `available` as a temporal clause, `assume` replacing `produce`, extendable stocks, whole number constraints, and unknowns that can now be booleans. Separated variable availability from variable value and finished the `unfunc` implementation including assumption handling. On the SMT side: uncertain values now translate directly to SMT rules (weights removed), added a framework for automatically switching solver logic when all variables are integers, and added pure boolean logic model support. Fixed a long list of bugs including ITE unpacking, type issues with booleans and unknowns, sibling rule pollution, and a tricky call stack issue. Upgraded charm/Bubbletea to v2 and fixed associated TUI bugs. Added unit tests for scenarios, unpacker, and asserts.

#### (4/24/2026)
Added invariant analysis and stricter syntax validation that catches more invalid specs at compile time. Fixed a bug in parallel run execution and improved component order handling. The SMT solver configuration now supports timeouts and memory limits, with warnings when solver output is unexpectedly large. Added a configurable threshold flag and an ASCII logo to the TUI.

#### (3/31/2026)
Fixed two bugs in swaps related to performance and nested stock properties. Finally implemented LLVM optimization passes. Resolved some long standing bugs around phi values and especially the spec clock. Clarified the interface so that no-sat does not return an error.

#### (3/25/2026)
Removing a lot of code smell. Working through a set of bad-spec validation gaps — cases where Fault compiled invalid specs silently rather than producing a clear error.
                                                                                                
#### (3/24/2026)
Improving error propagation from the listener to the TUI: replaced `os.Exit(1)` calls with panic/recover so errors are returned as Go error values, allowing the TUI to display the `ViewError` screen with phase context instead of crashing. Also added input validation to catch empty function/state blocks and reject variable names with underscores or other invalid patterns earlier in compilation.

#### (2/24/2026)
Adding charm's Bubbletea to give a nicer interface and further improve the readability of results.

#### (2/1/2026)
Made a lot of improvements to the generated smt logic, particularly around complex ORs, XORs, etc. Also fixed some bugs with the human readable output. 

#### (10/17/2025)
WOW! I had a lot of false starts in trying to refactor one of the messiest, most confusing sections of the compiler (translating llvm ir into SMT with SSA). But it's done now and `/smt` has been replaced with `/generator`

Some other updates to the SMT logic itself.

#### (6/8/2023)
Changing how imports work to allow for more complex specs. Also fixing some unrelated grammar ambiguities and parsing prioritization issues.

#### (9/19/2023)
Pushing a bunch of small patches and bug fixes in the ramp-up to presenting Fault at Strange Loop 2023 \o/

#### (8/31/2023)
Been doing a lot of work on how model outputs are displayed. Needed to fix how dead branches are filtered first. The default display is now formatted like an event log. Also added a static format that just outputs variable values.

#### (5/24/2023)
Introducing strings to Fault, plus fixing some bugs in the behavior of imports. Strings in Fault behave like booleans and allow easily readable rules to be defined for the model checker to solve. They are not treated as immutable but haven't yet figured out how I want to syntax to change their state to look yet.

#### (4/26/2023)
Adding support for indexes (ie accessing historical values in the model) there are some edge cases around branches that need to be worked through.

#### (4/13/2023)
BREAKING CHANGE. Adding support for altering the initial values of new instances of stocks and flows ended up requiring a lot of fundalmental changes, the big one being separating the initialization of model structs for the logic of a loop. Previously these both lived in the run block (`for 2 run{...}`) but now the run block has a optional `init{}` clause where initializations go, leaving the run block with just the steps the happen in the loop. The documentation and example specs have been updated to reflect this new construction.  

#### (3/29/2023)
Been doing a lot of work on improving how Fault is packaged and ultimately released. The Dockerfiles will remain available, but going to be stepping away from Docker as the preferred way to installing Fault in favor of a traditional build and release pipeline.

#### (2/15/2023)
Pretty substantial rewrite of assert and assumption rule generation. First ditched assumptions as a unique AST node and added an assume flag to AssertionStatements so they could be treated the same. Then modified the order of rules involving infixs and found several logic bugs from the old approach.

Along the way, made changes to LLVM IR generation that allow rounds to be tracked so that Fault knows when two states of different variables coexist in time. Will eventually use the same approach to get rid of LLVM IR metadata for tracking concurrency, which will eliminate the issues with some of LLVM optimization passes removing metadata.

#### (12/30/2022)
Taking another stab at the interface question and display of results. Settled on using mermaid to visualize the solutions received from the solver which is much more useful than what I was trying otherwise. This reintroduces the dotviz generation from way back with the prototype so I've also included generated mermaid viz for the state machine and the active stock-flow subsystems.

#### (11/30/2022)
Trying to finish up state charts exposed some problems with conditionals that needed to be addressed, plus some bugs and funny edge cases. But state charts are now done, including a reachability analysis verifying that the system is appropriately specified that I think will be opt-in for now.

#### (11/2/2022)
While working on adding state chart support I finally hit the limit on what the half-assed namespace implementation I started with could support. So I ended up spending the entire month of October writing a preprocesser that annotated the AST with the proper ids for each nameable node, then integrating it into a compiler. It took a long time but the code in the LLVM compilation stage is so much cleaner and neater now. Along the way found some previously unknown bugs and added some more tests to bone up mutation scores (will need more of this later)

#### (9/28/2022)
Adding state chart support to the parser and LLVM compiler, plus implementing logic around "this", cleaning up some dead code, plus some minor adjustments here and there.

#### (8/05/2022)
In order to prepare for state chart organization, added support for Booleans. Also tweaked the syntax to allow values to be overwritten within a flow.

#### (7/24/2022)
For the past couples of months I've been stuck on the Fault interface. When Z3 returns results how should that be displayed so that the user understands the failure case described by the model? This is tricky because Z3 will solve for all defined variables, even the ones in branches not relevant to the rest of the model.
Initially I was playing around with the idea of using Bubble Tea to do a more robust visual interface from the command line, but eventually a scrapped that as being too complicated. The real problem was filtering out inactive branches after the phi. I had a couple of pieced together approaches, but there was a lot of technical debt in figuring out SMT generation that made the code difficult to read and overwhelming. I finally decided to just completely rewrite the SMT package to make it a little bit easier to figure out and the bake in filtering of return values for the interface.

#### (3/18/2022)
Took another look at assert generation and made them tweaks. Found some bugs in unknown variables. Big deal is implemented temporal logic on assert generation. Now in addition to generating asserts for traditional temporal logic like "always", "eventually" and "eventually-always", Fault also has a set of specific temporal functions like "no more than" (nmt) and "no fewer than" (nft) which allow model checking a stable loop.

#### (2/2/2022)
In the process of adding support for unknown variables I realized I never fully connected the dots on uncertain values (whoops). So finished both of those although the logic around asserts over multiple instances is kind of wonky and brittle. May need a rethink.

#### (1/26/2022)
Removed the fuzzer for the time being. It wasn't really doing what I needed it to do and the newest version Go starts to roll out fuzzing functionality by default 🎉 As added some error handling around the lexer/parser.

#### Status (1/7/2022)
This started with an honest attempt to set up CI/CD on Fault's repo so that other people can start contributing, but debugging the CI/CD pipeline made me realize I have cross platform capability issues :facepalm:. Tried a bunch of different things and conveniently forgot to swash my commits before merging to main. All my dirty laundry is there to study!

Anyway! Long story short: Fault now has an installer and runs on Docker. It also has support for alternative SMT solvers rather than a dependency on Z3 ... at least in theory!

#### Status (12/05/2021)
Development of Fault kind of goes like this: I write a spec and then implement whatever features are currently missing in order to get it to run. This time I added something unexpected: support for nestled stocks (stocks of stocks). Adds a little complexity but makes the specs look so much cleaner.

#### Status (12/01/2021)
Using Go channels to compile parallel runs seemed like a clevel solution, but truthfully the problems with correctly handling SSA weren't offset by any benefits in performance. Might revist in the future as models grow more complex. For right now plain ordinary sequencial processing of all premutations works well.

Other major thing is parsing the SMT returned by the solver and formatting those results into a human friendly form. Laid some of the ground work on Uncertain types.

#### Status (10/11/2021)
Just finished the happy path on conditionals, want to shift to spec imports next. Still have to test LLVM IR -> SMTLib2 after LLVM optimization passes. 
