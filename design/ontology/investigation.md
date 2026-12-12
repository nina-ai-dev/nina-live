# The investigation (from the user, 2026-12-01): verbatim

> The starting material for the design. Its claims are the investigation's; verify each against its source before
> you rely on it, and against the actual Metis spec before you write LLP. Its LLP examples are illustrative, not
> executable Metis.

---

# Nina: from GraphRAG to an executable ontology

There is a particularly interesting direction for Nina here. The industry is moving beyond using ontologies merely to improve information retrieval, toward using them as the **operational representation of the world in which an AI agent exists, reasons and acts**.

Palantir is one of the most developed commercial examples of this approach. And your Metis/Mantis linear-logic runtime gives you an opportunity to implement something conceptually similar, but with a more explicit formal reasoning foundation.

I would distinguish five architectural stages:

| Architecture | What it provides |
|---|---|
| RAG | Access to relevant information |
| GraphRAG | Access to interconnected knowledge |
| Ontology-driven RAG | Understanding of entities, relationships and their semantics |
| Operational ontology | Knowledge of possible actions, constraints and consequences |
| Linear-logic operational ontology | Reasoning about actions, changing world states, resources, commitments and possible future scenarios |

MCP, which I assume you mean by MCB, is orthogonal to these stages. It provides a standard interface through which an agent can access knowledge and tools. It does not itself provide an ontology or reasoning semantics.

For Nina, I would target the fifth stage rather than simply adding GraphRAG to pi-core.

# 1. What Palantir is doing

Palantir explicitly distinguishes its ontology from a conventional semantic layer or knowledge graph.

Its architecture integrates four elements:

- **Data** — objects representing the real world.
- **Logic** — computations, rules, functions and models.
- **Actions** — operations that modify the represented world or external systems.
- **Security** — constraints governing who can see and modify what.

The ontology becomes the intermediary between AI, human operators, information sources and operational systems. Palantir's AIP architecture allows LLMs to operate inside this structured environment rather than independently interpreting disconnected APIs and databases. [Palantir](https://www.palantir.com/docs/foundry/architecture-center/ontology-system?utm_source=chatgpt.com)

This is very close to the architecture I would envision for Nina.

## Palantir concepts mapped to Nina

| Palantir Ontology | Nina equivalent |
|---|---|
| Object type | Metis entity type |
| Object instance | Instance of an entity in Nina's world |
| Property | Attribute or predicate |
| Link type | Typed relationship |
| Interface | Cross-domain capability contract |
| Derived property | Inferred predicate |
| Action type | Linear-logic transition |
| Function | External computation or tool |
| Security policy | Authorization predicate |
| Data integration | Plugins, MCPs, sensors |
| AIP Agent | pi-core + LLM |
| Operational workflow | Metis inference trace |
| Ontology SDK | Potential Nina ontology API |

The most interesting difference is that Palantir supports operational logic through functions and actions, whereas Nina could express significant parts of that logic directly through a formal reasoning language.

## Latest developments — November 2026

Palantir's developments this year reinforce this direction:

| Development | Significance for Nina |
|---|---|
| Derived ontology properties | Properties computed from other knowledge |
| Ontology interfaces | Generic capabilities shared by otherwise different entities |
| Interface actions | Common operations across different object types |
| Ontology SQL | Unified access to operational knowledge |
| Palantir MCP | External AI agents accessing platform capabilities |
| Pilot | Natural-language generation of ontology-backed applications |
| AIP Insight | Conversational exploration of the operational ontology |

The November 2026 announcements particularly emphasize direct querying of the ontology and generating applications backed by it. [Palantir](https://www.palantir.com/docs/foundry/announcements?utm_source=chatgpt.com)

There is a useful technical presentation from Palantir's March 2026 developer conference covering derived properties, interfaces and security primitives.

# 2. What is happening in the wider ontology community?

Palantir is not alone. Several projects are converging on similar concepts.

| Project | Main contribution | Relevance to Nina |
|---|---|---|---|
| Palantir Foundry | Operational ontology | Very high |
| AWS Agentic AI Semantic Layer | Ontology + symbolic reasoning | Very high |
| Zep / Graphiti | Temporal knowledge graphs and agent memory | Very high |
| Neo4j | Ontology-guided GraphRAG | High |
| FalkorDB | Automatic ontology discovery and graph retrieval | High |
| Microsoft GraphRAG | Extraction of interconnected knowledge from documents | Medium |
| OWL / RDF / SHACL | Formal knowledge representation and validation | High, as interoperability standards |

### AWS: neuro-symbolic architecture

AWS now has a reference architecture explicitly combining:

- Ontology engineering.
- Knowledge graphs.
- Symbolic reasoning.
- LLM-based semantic interpretation.
- Automated knowledge extraction.
- Event-driven inference.
- Knowledge validation.
- Agent orchestration.

This is remarkably aligned with the direction of your Mantis system. AWS separates neural interpretation from symbolic knowledge and reasoning, rather than expecting the LLM to perform everything. [AWS Documentation](https://docs.aws.amazon.com/prescriptive-guidance/latest/semantic-layer-agentic-ai-ontology-reasoning-virtual-knowledge-graph/semantic-layer-agentic-ai-ontology-reasoning-virtual-knowledge-graph.html?trk=article-ssr-frontend-pulse_little-text-block\&utm_source=chatgpt.com)

Reference: [AWS — Semantic Layer for Agentic AI using Ontology and Symbolic Reasoning](https://docs.aws.amazon.com/prescriptive-guidance/latest/semantic-layer-agentic-ai-ontology-reasoning-virtual-knowledge-graph/semantic-layer-agentic-ai-ontology-reasoning-virtual-knowledge-graph.html?trk=article-ssr-frontend-pulse_little-text-block&utm_source=chatgpt.com)

### Graphiti: temporal ontology and memory

Graphiti is particularly relevant to a personal assistant because it represents facts that change over time.

For example:

```text
Vlad works_on Project_A
Vlad works_on Project_B
Vlad no_longer_works_on Project_A
```

Instead of accumulating contradictory facts, Graphiti tracks the periods during which relationships were valid, when the system learned them and their provenance.

It also supports incremental knowledge extraction from conversations and structured sources. Gemini is among its supported model providers. [Zep](https://help.getzep.com/v2/graphiti/getting-started/overview?utm_source=chatgpt.com)

Repository: [getzep/graphiti](https://github.com/getzep/graphiti/blob/main/README.md?utm_source=chatgpt.com)

### FalkorDB: automatic ontology discovery

FalkorDB's November 2026 GraphRAG SDK supports ontology discovery from documents, proposals for extending an existing ontology and access through MCP.

An agent can retrieve the ontology itself and use it to navigate the available knowledge. [GitHub](https://github.com/FalkorDB/GraphRAG-SDK/blob/main/CHANGELOG.md?utm_source=chatgpt.com)

Repository: [FalkorDB GraphRAG SDK](https://github.com/FalkorDB/GraphRAG-SDK/blob/main/CHANGELOG.md?utm_source=chatgpt.com)

However, I would allow Nina to discover new facts automatically while requiring stronger validation for changes to her ontology and executable rules.

# 3. Can we encode an ontology into linear logic?

**Yes. And I think linear logic is particularly suitable for an ontology representing an agent's interaction with a dynamic world.**

A conventional ontology describes what exists and how things relate to one another.

A linear-logic ontology can additionally describe how the world changes, what actions are possible and under what circumstances.

There is already substantial academic precedent for this. Chris Martens' research on Ceptre demonstrates how linear logic can represent interactive worlds, social relationships, narrative structures and possible sequences of events. [CMU School of Computer Science](https://www.cs.cmu.edu/~cmartens/thesis/?utm_source=chatgpt.com)

Given our previous work on Nina's narrative-based domain catalog, this connection is particularly valuable.

## 3.1. Static ontology

Consider a conventional RDF-style knowledge graph:

```text
Kitchen       is_a       Room
CoffeeMachine is_a       Appliance
CoffeeMachine located_in Kitchen
CoffeeMachine produces   Coffee
Coffee        is_a       Beverage
```

In a linear-logic system, these can be represented as persistent predicates:

```text
!room(kitchen)
!appliance(coffee_machine)
!located_in(coffee_machine, kitchen)
!produces(coffee_machine, coffee)
!beverage(coffee)
```

The `!` exponential allows knowledge to be reused without consuming it.

Hierarchical knowledge can be represented through persistent inference rules:

```text
!∀x. appliance(x) ⊸ device(x)
!∀x. device(x) ⊸ physical_object(x)
```

This gives you a basic taxonomic ontology.

## 3.2. Dynamic ontology

Now introduce knowledge representing the current state of the world.

```text
coffee_machine_state(off)
water_available(2)
person_present(kitchen)
cup_empty(cup1)
```

Unlike persistent knowledge, these facts can be consumed and replaced.

```text
coffee_machine_state(off)
    ⊸ coffee_machine_state(on)
```

Making coffee becomes a transition:

```text
coffee_machine_state(on)
⊗ water_available(succ(N))
⊗ cup_empty(C)

    ⊸

coffee_machine_state(on)
⊗ water_available(N)
⊗ cup_contains(C, coffee)
```

Here the ontology represents not only the relationship between the coffee machine and coffee but also the transformation that produces coffee.

This is the fundamental difference.

| Knowledge graph | Linear-logic operational ontology |
|---|---|
| Coffee machine produces coffee | Coffee machine can produce coffee under certain conditions |
| Person owns a device | Person may be authorized to operate the device |
| Calendar contains meeting | Meeting creates a time commitment |
| Person requested something | Request creates a pending obligation |
| Sensor detects presence | Presence can trigger context-dependent behavior |
| Food is in refrigerator | Food can be consumed, reserved or become expired |

## 3.3. Action semantics and real-world feedback

For Nina, I would separate the logical decision to perform an action from its actual execution.

```text
requested(turn_on, kitchen_light)
⊗ state(kitchen_light, off)
⊗ authorized(user, kitchen_light)

    ⊸

pending_action(turn_on, kitchen_light)
⊗ state(kitchen_light, off)
⊗ authorized(user, kitchen_light)
```

The Home Assistant plugin receives the pending action.

Only after successful execution and confirmation should the symbolic world state change:

```text
pending_action(turn_on, kitchen_light)
⊗ confirmed(on, kitchen_light)
⊗ state(kitchen_light, off)

    ⊸

state(kitchen_light, on)
⊗ completed_action(turn_on, kitchen_light)
```

This prevents Nina from confusing an intended action with a successfully completed action.

These examples use illustrative linear-logic notation, not verified executable Metis syntax.

# 4. Nina's proposed cognitive architecture

I would introduce the ontology as a foundational component of Nina, rather than another plugin.

```text
                  REAL WORLD
                       │
       Sensors · APIs · News · Conversation
       Calendar · WhatsApp · Home Assistant
                       │
                       ▼
              Semantic perception
                LLM extraction
                       │
                       ▼
          ┌────────────────────────┐
          │     NINA ONTOLOGY      │
          │                        │
          │  Entities              │
          │  Relationships         │
          │  Events                │
          │  Temporal knowledge    │
          │  Actions               │
          │  Constraints           │
          │  Goals                 │
          │  Obligations           │
          └────────────┬───────────┘
                       │
                       ▼
          ┌────────────────────────┐
          │     METIS / MANTIS     │
          │                        │
          │  Symbolic inference    │
          │  State transitions     │
          │  Scenario generation   │
          │  Action validation     │
          │  Goal management       │
          └────────────┬───────────┘
                       │
                       ▼
               pi-core + Gemini
                       │
              Tools · MCP · Plugins
                       │
                       ▼
                  REAL WORLD
```

The important architectural principle is that Gemini is not the owner of the world model.

Gemini interprets unstructured information, proposes interpretations and actions, and expresses Nina's thoughts conversationally.

Metis provides explicit reasoning over the world model.

The plugins provide observations and executable capabilities.

# 5. The root ontology for Nina

I would organize the ontology into three levels, allowing Nina to operate at home, at work or independently on a mobile phone without duplicating her cognitive architecture.

## Level 1 — Upper ontology

These are universal concepts independent of any deployment.

| Domain | Concepts |
|---|---|
| Entity | Person, agent, organization, object |
| Space | Place, room, region, position |
| Time | Instant, interval, duration, recurrence |
| Event | Observation, occurrence, transition |
| State | Condition, availability, status |
| Action | Capability, operation, effect |
| Resource | Consumable, reusable, exclusive |
| Goal | Intention, objective, priority |
| Social | Role, relationship, authority |
| Commitment | Promise, request, obligation |
| Epistemic | Knowledge, belief, uncertainty, evidence |
| Causality | Cause, consequence, dependency |
| Value | Preference, benefit, cost |
| Communication | Message, conversation, topic |
| Attention | Relevance, urgency, interruption |

## Level 2 — Personal agent ontology

Concepts that characterize Nina as an autonomous personal assistant.

| Domain | Responsibilities |
|---|---|
| Personal memory | Remember people, conversations and experiences |
| Attention | Decide what deserves consideration |
| Initiative | Determine when proactive behavior is appropriate |
| Scheduling | Manage time and commitments |
| Communication | Handle messages and social interactions |
| Curiosity | Discover relevant new information |
| Preferences | Learn what users like and dislike |
| Persona | Maintain behavioral and emotional consistency |
| Tool awareness | Understand available capabilities |
| Self-awareness | Track system limitations and operational status |

## Level 3 — Deployment ontology

| Home | Workplace |
|---|---|
| Household | Organization |
| Family member | Employee |
| Guest | Visitor |
| Appliance | Office equipment |
| Household routine | Business process |
| Shopping list | Procurement |
| Food inventory | Project resources |
| Domestic task | Work assignment |
| Entertainment | Corporate media |
| Home security | Access management |

Your existing concept of a domain **director** in Metis fits naturally here. Each director specializes the common ontology for its operating environment while preserving Nina's identity and core reasoning capabilities.

# 6. The really interesting part: cross-domain inference

This is where Nina could become significantly more intelligent than conventional home assistants.

Traditional assistants organize knowledge into separate functional silos. Weather, calendar, news, cooking and messaging are independent applications.

An ontology allows these domains to interact.

| Domain combination | Emergent behavior |
|---|---|
| Weather + Calendar | Suggest leaving earlier because of rain |
| Cooking + Presence | Consider preparing coffee when someone arrives |
| News + Personal interests | Select relevant stories proactively |
| Calendar + Social relationships | Recognize the significance of a birthday |
| Shopping + Inventory | Identify missing ingredients |
| Weather + Energy | Suggest an appropriate time to run appliances |
| Conversation + Memory | Recall a relevant previous discussion |
| News + Professional knowledge | Explain implications of an industry development |
| Humor + Current situation | Generate contextually appropriate jokes |
| Commitments + Time | Detect a forgotten promise |
| Presence + Attention | Decide whether to speak or remain silent |

The ontology provides common vocabulary across these domains. Linear logic provides the mechanisms for their interaction.

# 7. Example: the NPR story about Maui venison

Incidentally, the NPR story you mentioned is real and was published today, November 30, 2026. It examines the intersection between controlling invasive deer populations and developing a commercial venison business. [northcountrypublicradio.org](https://www.northcountrypublicradio.org/news/npr/nx-s1-6054930/the-killing-of-an-invasive-deer?utm_source=chatgpt.com)

It is an excellent example of how Nina could process news beyond simply reading headlines.

### Semantic extraction

```text
species(axis_deer)
invasive_in(axis_deer, maui)

business(maui_nui_venison)
located_in(maui_nui_venison, maui)

commercializes(maui_nui_venison, venison)
contributes_to(deer_removal, population_control)

ecological_problem(invasive_species)
economic_activity(venison_production)
```

### Cross-domain associations

Nina could associate this information with multiple existing domains:

| Domain | Association |
|---|---|
| Ecology | Invasive species management |
| Economics | Converting environmental problems into economic resources |
| Agriculture | Wild meat production |
| Governance | Incentive design |
| Sustainability | Resource utilization |
| Ethics | Wildlife management |
| Systems thinking | Feedback loops and conflicting objectives |

### Higher-order reasoning

Nina could then recognize a potentially interesting structural tension:

```text
business_depends_on(X, resource)
⊗ intervention_reduces(resource)

    ⊸

potential_incentive_conflict(X, intervention)
```

This does not prove that the company behaves improperly. It identifies a possible structural conflict worth investigating.

Nina might initiate a conversation:

> I found an interesting story today. Maui has turned its invasive deer problem into a commercial venison industry. But there is a curious economic paradox: what happens to a successful business if it completely solves the problem on which it depends?

That is significantly more interesting than an automated news digest.

It represents **semantic curiosity driven by cross-domain symbolic associations**.

# 8. Knowledge, belief and uncertainty

One thing I would not do is represent everything extracted by Gemini as established knowledge.

Nina needs an epistemic ontology.

| Predicate | Meaning |
|---|---|
| `observed(P, Source)` | A source reported or observed P |
| `believes(P)` | Nina currently accepts P provisionally |
| `verified(P)` | P meets an established verification policy |
| `inferred(P, Rule)` | P follows from a symbolic rule |
| `hypothesized(P)` | P is a possible explanation |
| `contradicts(P, Q)` | Two statements are inconsistent |
| `valid_at(P, Time)` | A fact held at a particular time |
| `confidence(P, C)` | Assigned confidence or reliability |
| `unknown(P)` | Knowledge is currently insufficient |

Linear logic does not provide probabilistic reasoning automatically. Confidence management would require an additional policy, numerical functions or a probabilistic reasoning extension.

Similarly, full OWL semantics, including open-world reasoning, existential restrictions and identity handling, would need explicit implementation if you want compatibility with standard ontologies.

I would therefore separate **persistent ontology definitions** from **revisable knowledge**, **current linear state** and **historical events**.

# 9. Existing ontology standards worth reusing

There is no need to invent all the vocabulary from scratch.

| Standard | What Nina could reuse |
|---|---|
| [Schema.org](https://schema.org/?utm_source=chatgpt.com) | People, organizations, events, places, products |
| [SAREF](https://saref.etsi.org/?utm_source=chatgpt.com) | Smart appliances, devices and capabilities |
| [SOSA/SSN](https://www.w3.org/TR/vocab-ssn/?utm_source=chatgpt.com) | Sensors, observations and actuators |
| [OWL-Time](https://www.w3.org/TR/owl-time/?utm_source=chatgpt.com) | Temporal relationships |
| [PROV-O](https://www.w3.org/TR/prov-o/?utm_source=chatgpt.com) | Knowledge provenance |
| [FOAF](http://xmlns.com/foaf/spec/?utm_source=chatgpt.com) | People and social relationships |
| [SKOS](https://www.w3.org/TR/skos-reference/?utm_source=chatgpt.com) | Concepts, categories and taxonomies |
| [Wikidata](https://www.wikidata.org/?utm_source=chatgpt.com) | General world knowledge |

I would import selected subsets into Metis rather than attempting to load these entire ontologies into the inference runtime.

# 10. Proposed Nina ontology repository

Given the existing Nina ecosystem, I would create a dedicated repository named `nina-ontology`.

```text
nina-ontology/
│
├── upper/
│   ├── entity
│   ├── time
│   ├── space
│   ├── event
│   ├── action
│   ├── resource
│   ├── causality
│   └── epistemology
│
├── agent/
│   ├── attention
│   ├── memory
│   ├── curiosity
│   ├── initiative
│   ├── commitment
│   ├── persona
│   └── communication
│
├── domains/
│   ├── home
│   ├── workplace
│   ├── social
│   ├── weather
│   ├── media
│   ├── news
│   ├── calendar
│   ├── finance
│   └── health
│
├── cross-domain/
│   ├── associations
│   ├── relevance
│   ├── humor
│   ├── analogy
│   ├── anticipation
│   └── conflict
│
├── adapters/
│   ├── home-assistant
│   ├── google
│   ├── whatsapp
│   ├── rss
│   └── wikidata
│
├── interfaces/
│   ├── rdf
│   ├── mcp
│   └── metis
│
└── tests/
    ├── consistency
    ├── inference
    ├── transitions
    └── scenarios
```

For the first implementation, I would use SQLite for persistent entities, relationships, provenance and event history, with Metis handling the relevant working state in memory.

You do not necessarily need a dedicated graph database at Nina's scale. You can introduce Graphiti or FalkorDB later if graph retrieval and automatic knowledge extraction become sufficiently complex.

# 11. Recommended research material

| Resource | What to investigate |
|---|---|
| [Palantir Ontology Architecture](https://www.palantir.com/docs/foundry/architecture-center/ontology-system?utm_source=chatgpt.com) | Operational ontology design |
| [Palantir AIP Architecture](https://www.palantir.com/docs/foundry/architecture-center/aip-architecture?utm_source=chatgpt.com) | Connecting LLMs to operational ontologies |
| [AWS Neuro-symbolic Semantic Layer](https://docs.aws.amazon.com/prescriptive-guidance/latest/semantic-layer-agentic-ai-ontology-reasoning-virtual-knowledge-graph/semantic-layer-agentic-ai-ontology-reasoning-virtual-knowledge-graph.html?trk=article-ssr-frontend-pulse_little-text-block&utm_source=chatgpt.com) | Integration of symbolic and neural reasoning |
| [Chris Martens — Programming Interactive Worlds with Linear Logic](https://www.cs.cmu.edu/~cmartens/thesis/?utm_source=chatgpt.com) | Formal foundations for dynamic world models |
| [Zep Temporal Knowledge Graph Paper](https://arxiv.org/abs/2501.13956?utm_source=chatgpt.com) | Temporal agent memory |
| [Stanford Encyclopedia — Linear Logic](https://plato.stanford.edu/archives/spr2023/entries/logic-linear/?utm_source=chatgpt.com) | Formal foundations and semantics |

One limitation of this research: YouTube throttled access to your original video, so I could not verify its transcript or the specific discussion at 6:51. The comparison above is based on your description and the retrieved technical sources.

# 12. My recommendation for Nina

I would define the next architectural milestone as an **Executable Cognitive Ontology**.

The division of responsibility would be:

| Component | Responsibility |
|---|---|
| RAG | Nina's library |
| Knowledge graph | Nina's interconnected knowledge |
| Ontology | Nina's conceptual understanding of the world |
| Metis linear logic | Nina's reasoning about changes and possibilities |
| Mantis | Nina's cognitive steering |
| Gemini Flash | Nina's semantic interpretation and verbal expression |
| pi-core | Nina's operational tool access |
| Plugins | Nina's perception and interaction with the external world |

The most valuable direction is to allow the ontology to participate in the generation of inference traces, not just provide retrieved text to the LLM.

For example, Nina receives a news event. This event activates several domains, generates associations, identifies a possible contradiction or interesting analogy, checks personal relevance, and eventually decides whether to initiate a conversation.

The LLM then verbalizes that inference trace.

That would give Nina a mechanism for spontaneous, contextually meaningful behavior without depending entirely on the spontaneous reasoning of Gemini.

**Palantir builds an operational ontology for an organization. Nina could build an operational cognitive ontology for an individual agent inhabiting a changing world.**
