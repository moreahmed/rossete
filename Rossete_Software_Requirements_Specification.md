# Rossete --- Software Requirements Specification (SRS)

**Product category:** Worldbuilding · Knowledge management ·
Collaborative storytelling\
**Document type:** Software Requirements Specification\
**Status:** Product definition and functional baseline\
**Version:** 1.0

------------------------------------------------------------------------

## 1. Product Overview

Rossete is an integrated worldbuilding, storytelling, knowledge
organization, and publishing platform. It provides a unified workspace
where users can create fictional or historical universes, organize
information, establish relationships between entities, write stories,
collaborate with others, and publish their work.

Its fundamental architectural concept is that **everything revolves
around interconnected Cards**. Rather than maintaining separate
documents, spreadsheets, maps, and wikis, Rossete connects these
different representations to a common information system.

A character created as a Card, for example, can subsequently appear in a
family tree, a map, a timeline, a story, a relationship network, and
other parts of the same world.

Rossete is not simply a wiki or writing application. It is an
interconnected content ecosystem with specialized tools operating over
shared world data.

## 2. Product Objectives

Rossete is designed to:

1.  Provide a centralized environment for creating and managing complex
    worlds.
2.  Represent information through structured, customizable Cards.
3.  Connect characters, places, organizations, events, objects, and
    other entities.
4.  Present information through different visual and organizational
    systems.
5.  Support both structured worldbuilding and free-form creative work.
6.  Provide contextual writing assistance and AI-powered capabilities.
7.  Enable collaboration between multiple creators.
8.  Support different interpretations and versions of the same world.
9.  Enable storytelling, campaign management, and content publishing.
10. Allow creators to extend the platform through additional tools and
    integrations.

## 3. Main System Structure

The product can be understood through the following hierarchy:

``` text
Account and User Profile
└── World
    ├── Cards
    ├── Sections and Documents
    ├── Specialized Tools
    ├── Projects
    ├── Eras
    ├── Collaborators
    └── Outputs
        ├── Stories
        ├── Maps
        ├── Timelines
        ├── Wikis
        ├── Graphs
        └── Publications
```

The important distinction is that these are not necessarily independent
modules containing duplicated information. They operate on shared world
content, with different tools presenting and manipulating it.

## 4. Core Content Management System

### 4.1 Worlds

A World is the main container for a creative universe or project. It
contains the information, documents, tools, settings, collaborators, and
publishing configurations associated with that universe.

**World management requirements:**

-   Create, rename, and delete Worlds.
-   Define a World description and genre.
-   Configure a World-specific theme.
-   Organize content within a hierarchical document sidebar.
-   Maintain a media gallery.
-   Configure Card types and templates.
-   Invite collaborators and assign roles.
-   Import and export World content.
-   Archive deleted documents and restore them.
-   Manage published websites and stories.

Worlds also support multiple Eras, allowing creators to represent
different historical or narrative versions of the same universe.

### 4.2 Cards --- The Central Information Unit

Cards are the primary entities used to represent virtually anything
inside a World. They function like structured encyclopedia entries.

Examples of Card categories include:

-   Characters and people.
-   Locations, cities, and regions.
-   Factions, organizations, and families.
-   Items, artifacts, and equipment.
-   Creatures and species.
-   Events and other custom entities.

**Card structure and functionality:**

  -----------------------------------------------------------------------
  Component                           Description
  ----------------------------------- -----------------------------------
  Name                                Main identifier of the entity.

  Alias                               Alternative names used to recognize
                                      and reference the entity.

  Type                                Defines the category of the Card.

  Subtype                             Provides more specific
                                      classification.

  Cover image                         Visual representation, with crop
                                      and rotation controls.

  Properties                          Structured attributes and
                                      relationships.

  Content blocks                      Text, media, and embedded tool
                                      content.

  Templates                           Reusable structures for creating
                                      Cards of the same type.
  -----------------------------------------------------------------------

Users can change a Card's type after creation. Cards can also be nested
under other documents in the sidebar.

### 4.3 Custom Types and Templates

The system allows users to define their own information models rather
than forcing everyone to use a fixed collection of entity types.

For example, a historical World might define:

-   Monarch
-   Dynasty
-   Kingdom
-   Military Unit
-   Historical Event
-   Treaty

A game-development team might instead define:

-   Character
-   NPC
-   Quest
-   Mission
-   Weapon
-   Ability
-   Environment
-   Gameplay Mechanic

Each type can have its own template, making newly created Cards follow a
consistent structure.

The platform publishes shared system Card types, subtypes, and reusable
templates for every World. Catalog updates are available to existing and
new Worlds. World members can create their own definitions and duplicate
system templates into editable World templates. Cards created with shared
definitions belong to the World where they are created.

### 4.4 Properties System

Properties provide structured information about a Card without requiring
everything to be written in its descriptive body.

Example:

  Property   Value
  ---------- -------------
  Name       King Arthur
  Type       Character
  Subtype    Monarch
  Age        42
  Kingdom    Camelot
  Dynasty    Pendragon
  Status     Alive
  Spouse     Guinevere
  Height     185 cm

Property types should support:

-   Text-based values.
-   Numeric values.
-   Dates and times.
-   Boolean values.
-   Selectable options and categories.
-   References to other Cards.
-   Structured relationships between entities.
-   Other extensible property types.

This makes Cards useful as structured data records, not just text pages.
For example, a Kingdom Card can reference its ruling dynasty, while a
Character Card can reference family members.

## 5. Document Sections and Content Blocks

Rossete separates the concept of a document from the blocks that make up
its content.

A document can contain multiple blocks, and tools can provide their own
specialized block types.

### 5.1 Content Block System

The block ecosystem should include:

  Block           Purpose
  --------------- ------------------------------------------------
  Text            Descriptions, notes, and written information.
  Media           Images and other visual content.
  Map             Embed an existing map into another document.
  Canvas          Visual boards and mind maps.
  Timeline        Display historical events and periods.
  Relation Tree   Display relationships between entities.
  Tables          Display structured information and statistics.
  Notes           Store additional contextual information.
  Embeds          Integrate external or other tool content.

This allows users to build documents with different layouts and
combinations of information instead of relying on one rigid page format.

### 5.2 Organization and Sections

The system provides multiple organizational levels:

1.  Worlds separate major creative universes.
2.  Tabs separate the major working environments.
3.  Sidebar folders and nested documents organize content.
4.  Card types and subtypes classify entities.
5.  Content blocks organize information inside documents.
6.  Wiki sections organize published content for readers.

Users can customize the World Editor sidebar, create nested documents,
rename and delete documents, and organize their workspace according to
their workflow.

## 6. Connection and Relationship System

The connection system is one of the most important features of Rossete.
Its purpose is to transform isolated information into a connected
knowledge network.

### 6.1 Card References and Automatic Linking

Users can connect existing Cards through written content using:

-   `@` mentions.
-   Card names.
-   Card aliases.
-   Automatically recognized mentions.

When an existing Card is mentioned in another document, the mention can
become a clickable reference to that Card.

For example, a character description might contain:

> Arthur is the king of Camelot and the husband of Guinevere.

The names can link directly to their respective Cards.

### 6.2 Entity Recognition

The system recognizes potential entities that have been mentioned in
written content but do not yet exist as Cards.

The process is:

1.  The user writes or pastes content.
2.  The recognition system identifies potential entities, such as
    people, locations, organizations, and events.
3.  The system checks whether matching Cards already exist.
4.  Existing entities can be linked; new entities can be suggested for
    creation.
5.  The user reviews suggestions and chooses whether to create or link
    Cards.
6.  The user can select an appropriate Card type and complete its
    information.

This reduces the need to interrupt writing to manually create every
entity.

### 6.3 Auto-Linking Versus Entity Detection

These are two separate systems:

  -----------------------------------------------------------------------
  System                              Function
  ----------------------------------- -----------------------------------
  Entity Detection                    Recognizes potential new entities
                                      that have not yet been created as
                                      Cards.

  Auto-Linking                        Recognizes mentions of existing
                                      Cards and links them automatically.
  -----------------------------------------------------------------------

Both should be configurable through World Preferences.

### 6.4 Visual Relationship Systems

Rossete should provide dedicated tools for representing relationships
visually:

-   Relation Trees for hierarchical and interpersonal relationships.
-   World Graphs for visualizing connections between World entities.
-   Maps for geographic relationships.
-   Timelines for chronological relationships.

These visual tools may maintain their own presentation-specific
structures. The system should not assume that a relationship entered in
a Card property automatically creates an edge in every visual tool. Any
synchronization between these representations should be explicitly
defined.

## 7. Recognition and AI Assistance System

Rossete uses AI as an organizational and contextual assistant rather
than merely as a content-generation engine.

### 7.1 Guided Templates

Guided Templates help users transform unstructured thoughts into
organized Card content.

Workflow:

1.  The user creates an empty Card.
2.  The user selects an appropriate Guided Template.
3.  The user writes or pastes unstructured information.
4.  AI reorganizes the information into a cleaner structure.
5.  The user reviews and continues editing.

Templates can be specific to certain Card types, while other types can
use a general Freeform option.

The system should prioritize restructuring user-provided information and
preserving its meaning. It should not silently invent facts or alter
established lore.

### 7.2 Entity Detection

The AI-assisted recognition system identifies potential characters,
locations, organizations, events, and other entities mentioned in
written content.

Its primary purpose is to help users build their knowledge base while
writing.

### 7.3 Contextual Writing AI Assistant

Rossete shall provide a contextual AI writing assistant integrated into
the writing environment.

Unlike a generic chatbot, this assistant should be aware of the current
World and the information relevant to the user's writing task.

The assistant should be able to:

-   Answer questions about existing World lore.
-   Retrieve and summarize relevant Cards and documents.
-   Explain relationships between characters, places, organizations, and
    events.
-   Help maintain consistency with established World information.
-   Identify possible contradictions between new writing and existing
    lore.
-   Suggest relevant Cards and references while the user writes.
-   Help rewrite, clarify, expand, or summarize selected passages.
-   Assist with tone, grammar, structure, and narrative flow.
-   Help organize notes and convert rough ideas into structured content.
-   Distinguish established facts from assumptions or newly proposed
    ideas.
-   Reference the information used to formulate an answer whenever
    possible.

The assistant should respect the user's creative authority. It may
suggest changes, but it must not silently modify Cards, documents, or
established lore.

Users should be able to control the context supplied to the assistant
and explicitly request that it use selected documents, Cards, or the
wider World.

### 7.4 AI Policies and Controls

-   AI assistance shall be optional.
-   Users shall be able to disable AI features through World
    Preferences.
-   AI-generated or AI-modified content shall require user approval
    before being applied to existing content.
-   The assistant should distinguish source-backed information from
    generated suggestions.
-   The system should clearly communicate when external AI processing is
    involved.
-   User content shall be handled according to a transparent privacy
    policy.

## 8. Specialized Worldbuilding Tools

Rossete uses a modular tool architecture. Instead of implementing every
feature directly inside the Card editor, it provides specialized tools
that can create their own documents and also embed their functionality
inside other documents.

### 8.1 Interactive Maps

Maps provide a geographic representation of the World.

**Features:**

-   Import an existing map image or use an available image.
-   Add pins representing locations and other Cards.
-   Create custom geographic regions using polygon points.
-   Attach regions to Cards.
-   Add text labels.
-   Customize region colors, patterns, opacity, and labels.
-   Organize map elements into layers.
-   Replace the background map without losing existing pins and regions.
-   Drag Cards directly onto the map to create pins.

Maps are intended to provide an interactive annotation and organization
layer over an imported map image, rather than requiring users to draw an
entire map from scratch.

### 8.2 Timelines and Historical Systems

Timelines organize historical events chronologically.

**Calendar configuration:**

-   Earth-style calendar.
-   Generic calendar with 12 months and 30 days each.
-   Custom calendars.
-   Custom month names.
-   Custom days per month.
-   Custom hours per day.
-   Reusable calendar presets.

**Historical organization:**

  -----------------------------------------------------------------------
  Element                             Function
  ----------------------------------- -----------------------------------
  Ages                                Extended periods spanning multiple
                                      years, represented by bars.

  Events                              Individual occurrences at specific
                                      dates.
  -----------------------------------------------------------------------

Each Age or Event can contain:

-   Name.
-   Description.
-   Image.
-   Color.
-   Icon.
-   Links to Cards.
-   Configurable date precision.

The system should support linear and cyclical time. Cyclical time allows
multiple Eras, each with its own year range and suffixes. This is useful
for fictional calendars and historical systems that reset their year
numbering.

### 8.3 Relation Trees

Relation Trees are visual diagrams for representing hierarchical and
interpersonal relationships.

**Features:**

-   Create nodes representing characters or other entities.
-   Connect nodes to existing Cards.
-   Create independent nodes without Cards.
-   Add nodes in different directions.
-   Define custom relationship types.
-   Associate icons with relationships.
-   Edit connection lines.
-   Use solid, dashed, or dotted lines.
-   Reposition relationship endpoints.
-   Add freehand drawings and text.
-   Mark characters as alive or deceased.
-   Create variants of the same tree.

Variants are useful for showing different family structures or
relationships across different periods.

### 8.4 World Graph

The World Graph provides a visual way to explore connections between
entities.

Unlike a Relation Tree, which is manually structured around specific
relationships, the Graph is intended to provide a broader network view
of connected World information.

Potential capabilities include:

-   Displaying Cards as nodes.
-   Displaying relationships as edges.
-   Filtering by Card type.
-   Searching for specific entities.
-   Exploring neighboring and indirectly connected entities.
-   Navigating from a graph node to its Card.
-   Adjusting graph layout and visual presentation.

The exact graph filtering, layout, and editing behavior should be
defined during detailed design.

### 8.5 Infinite Canvas

The Canvas is a free-form visual workspace.

**Features:**

-   Add Cards.
-   Add images.
-   Add text.
-   Organize content into sections.
-   Group related elements.
-   Freehand drawing.
-   Build mind maps.
-   Create moodboards.
-   Arrange visual references and brainstorming material.

Its primary purpose is to support non-linear thinking and visual
organization rather than structured document editing.

### 8.6 Tables and Sheets

Tables provide structured, tabular information.

They are useful for:

-   Inventories.
-   Character statistics.
-   Equipment attributes.
-   Prices and economic data.
-   Population figures.
-   Game balance information.
-   Other numerical or categorized datasets.

Tables should support appropriate data types, editable cells, and
reusable structured information.

### 8.7 Notes and Conversation

The built-in tools should also include:

-   **Notes:** Additional information and supporting documentation.
-   **Conversation:** A dedicated conversation tool for discussion and
    collaboration.
-   **Embed:** Embedding external or other tool content.
-   **3D Model Viewer:** Viewing 3D assets.
-   **Radar Chart:** Visualizing multidimensional statistics.

## 9. Storytelling and Writing System --- Quill

Quill is Rossete's dedicated writing environment.

It allows users to write novels, short stories, fanfiction, chapters,
and other narrative content using the information already stored in
their World.

### 9.1 Story Management

A story contains:

-   Book title.
-   Cover image.
-   Chapters.
-   Drafts.
-   Writing content.
-   Supporting notes.
-   Embedded World documents.

Users can manage multiple documents while writing.

### 9.2 Contextual Writing

One of Quill's most important features is its integration with the World
Editor.

While writing, users can:

-   Open character Cards.
-   Open location Cards.
-   Reference maps.
-   Access notes.
-   Browse relationship trees.
-   View the World Graph.
-   Use detected entity suggestions.
-   Reference other documents without leaving the writing environment.
-   Ask the contextual AI assistant questions about their World.

This means writers do not need to switch between separate applications
to verify their own lore.

### 9.3 Writing Assistance

Quill includes:

-   Auto-linking of existing Cards.
-   Entity Detection.
-   Manual linking through text selection or `@` mentions.
-   Revision History for drafts.
-   Undo and redo.
-   Focus Mode.
-   A customizable writing interface.
-   Different fonts and background styles.
-   A document-focused reading and presentation mode.
-   Contextual AI writing assistance.

### 9.4 Notes and Annotations

Users can create general notes or attach notes to specific chapters.

They can also highlight a passage and create a note associated with that
passage.

### 9.5 Audio Mode

Quill provides an Audio Mode for adding sound to stories.

Users can select or upload audio and associate it with:

-   Individual paragraphs.
-   Entire chapters.

This allows readers to experience stories with background music,
ambience, and contextual sound effects.

### 9.6 Publishing

Quill supports a dedicated publishing mode.

Users can:

-   Preview their stories.
-   Customize their reading presentation.
-   Choose which chapters to publish.
-   Export their content.
-   Publish stories through Rossete.
-   Share published story links.

## 10. Wiki and Publishing System

The Wiki system converts the internal World database into a
reader-friendly knowledge website.

Unlike the World Editor, which is intended for creators, the Wiki is
designed for audiences.

### 10.1 Wiki Content

A Wiki can contain:

-   Cards.
-   Characters.
-   Locations.
-   Factions.
-   Maps.
-   Other supported documents.
-   Organized sections.
-   Links between documents.

### 10.2 Navigation

Readers can navigate through:

-   Search.
-   Sections organized by Card types and subtypes.
-   Links inside Card descriptions.
-   Interactive map pins.

### 10.3 Publishing Visibility

The system should support the following visibility options:

  Visibility           Access
  -------------------- ---------------------------------------
  Private              Creator and authorized collaborators.
  Unlisted             People with the shared link.
  Password-protected   People with the link and password.
  Public               Publicly accessible Wiki.

### 10.4 Publishing Customization

The creator can:

-   Select which documents appear.
-   Select which document groups are displayed.
-   Hide entire documents.
-   Hide individual content blocks.
-   Mark specific text as spoilers.
-   Preview desktop, tablet, and mobile layouts.
-   Customize the Wiki's appearance.

A published Wiki should be treated as a published snapshot. Changes to
the original content should require republishing to update the published
version.

## 11. Collaboration and Connection Between Users

Rossete supports collaborative creative work rather than restricting a
World to one person.

### 11.1 World Membership

A user can invite other users to participate in a World. The World Info
panel contains collaboration settings and role management.

### 11.2 Permission System

The membership system should provide the following roles:

-   **Owner:** Full control over the World, its settings, membership,
    and ownership.
-   **Admin:** Manages World content, members, and most configuration.
-   **Editor:** Creates and modifies permitted content.
-   **Viewer:** Accesses permitted content without modifying it.

Permissions should be enforced consistently across the World Editor,
tools, documents, and publishing workflows.

### 11.3 Real-Time Collaboration

The platform should support:

-   Live collaborative editing.
-   Live cursors.
-   User presence.
-   Shared documents.
-   Shared application state.
-   Multiple collaborators working in the same environment.

The interface should remain responsive while collaborators work. Local
changes should not need to wait for a network round trip before
appearing to the user.

### 11.4 Shared Content

Collaboration is centered on the World. Collaborators should work with
the same underlying Cards and documents rather than maintaining
independent copies.

### 11.5 Sharing Individual Documents

Users should be able to share individual documents through dedicated
links.

Depending on the selected permissions, these links can provide read-only
access or editing access to the specific document.

### 11.6 External Audience Connections

The collaboration system is distinct from public publishing. Rossete
should support three interaction models:

1.  **Internal collaboration:** Invited members participate in the
    World.
2.  **Document sharing:** Selected users access specific documents.
3.  **Public distribution:** Readers access published Wikis and stories.

## 12. Eras and Projects

These are important architectural concepts that go beyond ordinary
folder organization.

### 12.1 Eras

An Era represents an alternative version of the same World at a
different point in its history.

For example:

-   First Age.
-   Second Age.
-   Third Age.
-   The World 500 years in the future.

An Era should inherit the World's existing content by reference where
appropriate rather than copying the entire collection of documents.

This enables creators to work with alternate historical states while
preserving the original universe.

### 12.2 Projects

Projects provide separate instances of applications within the same
World.

For example, a tabletop group could have:

-   Main campaign.
-   Alternative campaign.
-   Development/testing campaign.

All of them can access the same shared World information without
duplicating all Cards.

The application's own state and documents can be scoped to individual
Projects.

**Important distinction:**

  Concept    Responsibility
  ---------- ---------------------------------------------
  World      Shared universe and underlying content.
  Era        Version of the World's content.
  Project    Separate instance of an application.
  Document   Individual content item.
  Tool       Specialized document creation capability.
  App        An application providing its own workspace.
  Block      An embeddable representation of a tool.

## 13. Tools Library and Workshop

The Tools system makes Rossete extensible.

Instead of being limited to the original platform features, users can
install additional tools created by Rossete or other developers.

### 13.1 Explore

A discovery section for available tools.

Features include:

-   Search tools.
-   Browse by category.
-   View tool descriptions.
-   Try tools.
-   Add tools to a World.
-   Create documents directly using tools.

Categories can include writing, worldbuilding, research, and visual
organization.

### 13.2 Library

The Library contains tools installed in the current World.

Users can remove installed tools without deleting documents previously
created with them.

### 13.3 Workshop

The Workshop provides development infrastructure for creating custom
tools.

Its capabilities include:

-   Developing custom tools.
-   Using the Rossete SDK.
-   Creating custom document types.
-   Building custom document editors.
-   Creating embeddable blocks.
-   Publishing tools for other users.
-   Installing tools created by other developers.

Published tools may undergo moderation and review to protect users and
the platform.

### 13.4 Developer API and Integrations

The developer platform should expose interfaces such as:

  Interface    Purpose
  ------------ -----------------------------------------------
  REST API     Programmatic access to World data.
  MCP Server   Connect AI agents and MCP-compatible clients.
  CLI          Manage Worlds and tools from a terminal.
  SDK          Develop custom tools and integrations.

These interfaces should use the user's account permissions rather than
introducing an unrelated authorization system.

## 14. Workspace and User Interface

The workspace acts as the main shell that hosts the different parts of
Rossete.

### 14.1 Global Navigation

-   World navigation sidebar.
-   Account settings.
-   Creator profile.
-   Current World selector.
-   World information panel.
-   Multiple workspace tabs.
-   New Tab functionality.
-   World-wide search.

### 14.2 Main Tabs

The principal working environments are:

1.  World Editor.
2.  Tools.
3.  Wikis.
4.  Quill.

Each environment has its own responsibilities but accesses the same
underlying ecosystem.

### 14.3 World Info Panel

The panel should contain several configuration areas:

  Section         Responsibilities
  --------------- ----------------------------------------
  World Info      Name, description, and genre.
  Types           Custom Card types and templates.
  Media           Media Gallery.
  Collaboration   Members and roles.
  Site            Published content and settings.
  Theme           Workspace appearance.
  Import          Import existing material.
  Export          Export World content.
  Preferences     AI, recognition, and linking settings.
  Archive         Deleted documents and restoration.

### 14.4 Workspace Utilities

The workspace may also include:

-   Home Page.
-   World Info.
-   Radio.
-   Clock.
-   Feedback controls.

The Radio provides ambient music and themed listening stations to
support creative immersion.

### 14.5 Visual Customization

-   Per-World themes.
-   Dark interface.
-   Custom Wiki appearance.
-   Quill styling.
-   Different writing fonts and backgrounds.

### 14.6 Tablet-Oriented Interaction

The interface should accommodate:

-   Large touch targets.
-   Long-press context menus.
-   Dragging content between panels.
-   Stylus drawing on Canvas.
-   Side-by-side layouts.

## 15. Media and Asset Management

Rossete provides a centralized Media Gallery for managing images and
other visual resources.

**Functional requirements:**

-   Upload media.
-   Browse available assets.
-   View which images are attached to Cards.
-   Organize media using type tags.
-   Select images for Cards.
-   Reuse images across documents.
-   Change Card cover images.
-   Crop and rotate images.
-   Use images in Maps, Canvas, and other supported tools.
-   Maintain a collection of reusable visual references.

The World Info panel provides access to the Media Gallery.

## 16. Content Storage, History, and Recovery

The system provides automatic content persistence and recovery
functionality.

### 16.1 Automatic Saving

Users should not need to manually save every change.

The platform should support a local-first interaction model where
editing remains responsive without waiting for network communication,
with changes synchronized when connectivity returns.

### 16.2 Revision History

Documents should support revision history.

This allows users to inspect previous document states and recover from
accidental modifications. Quill should also provide draft-level revision
history.

### 16.3 Archive

Deleted documents should be moved into an Archive where users can:

-   Search deleted documents.
-   Restore documents.
-   Permanently delete documents.

### 16.4 Import and Export

World-level import and export functionality should be available to all
users.

The system should clearly document supported formats, export scope, and
how references between Cards and documents are preserved.

## 17. Subscription and Availability Policy

Rossete shall not implement subscription tiers, paid feature gates, or
subscription-dependent access at this stage.

**Product availability requirements:**

-   All core features shall be available to every user.
-   All built-in tools shall be available without payment.
-   Collaboration shall not be restricted by subscription tier.
-   AI assistance shall be available without a subscription-based
    feature gate.
-   Publishing capabilities shall be available without
    subscription-based restrictions.
-   Customization and workspace features shall not be locked behind paid
    plans.
-   The Tools Library and Workshop shall be accessible to all users.
-   No feature shall require an upgrade to a paid subscription.

The system may introduce monetization in the future, but the current
product scope assumes that all functionality is free and available.

## 18. Consolidated Functional Requirements

Priority definitions:

-   **P0:** Fundamental functionality.
-   **P1:** Essential supporting functionality.
-   **P2:** Advanced functionality.
-   **P3:** Optional or extensible functionality.

  -----------------------------------------------------------------------
  ID                      Requirement             Priority
  ----------------------- ----------------------- -----------------------
  FR-001                  The system shall        P0
                          support user accounts   
                          and creator profiles.   

  FR-002                  The system shall        P0
                          support creating and    
                          managing multiple       
                          Worlds.                 

  FR-003                  Each World shall have   P0
                          customizable metadata   
                          and settings.           

  FR-004                  The system shall        P0
                          support customizable    
                          Card types and          
                          subtypes.               

  FR-005                  The system shall        P0
                          support creating,       
                          editing, and deleting   
                          Cards.                  

  FR-006                  Cards shall support     P0
                          aliases, images,        
                          properties, and content 
                          blocks.                 

  FR-007                  The system shall        P1
                          support reusable Card   
                          templates.              

  FR-008                  The system shall        P0
                          support typed           
                          properties and Card     
                          references.             

  FR-009                  The system shall        P0
                          support hierarchical    
                          document organization.  

  FR-010                  The system shall        P1
                          support automatic       
                          mention linking.        

  FR-011                  The system shall        P1
                          recognize potential new 
                          entities in written     
                          content.                

  FR-012                  The system shall        P2
                          provide optional        
                          AI-assisted Guided      
                          Templates.              

  FR-013                  The system shall        P1
                          provide a contextual AI 
                          writing assistant aware 
                          of World content.       

  FR-014                  The AI assistant shall  P1
                          help retrieve, explain, 
                          and check consistency   
                          of World information.   

  FR-015                  The system shall        P1
                          support interactive map 
                          documents.              

  FR-016                  Maps shall support      P1
                          pins, zones, labels,    
                          and layers.             

  FR-017                  The system shall        P1
                          support configurable    
                          historical timelines.   

  FR-018                  Timelines shall support P1
                          Ages, Events, and       
                          custom calendars.       

  FR-019                  The system shall        P1
                          support visual Relation 
                          Trees.                  

  FR-020                  The system shall        P2
                          support visual World    
                          Graphs.                 

  FR-021                  The system shall        P1
                          support infinite visual 
                          Canvases.               

  FR-022                  The system shall        P1
                          support tables and      
                          structured data sheets. 

  FR-023                  The system shall        P1
                          support reusable Notes  
                          and embedded content.   

  FR-024                  The system shall        P1
                          provide a dedicated     
                          story-writing           
                          environment.            

  FR-025                  Stories shall support   P1
                          chapters, drafts, and   
                          revision history.       

  FR-026                  The writing environment P1
                          shall support           
                          contextual World        
                          references.             

  FR-027                  The system shall        P3
                          support paragraph-level 
                          and chapter-level       
                          audio.                  

  FR-028                  The system shall        P2
                          support publishing      
                          stories.                

  FR-029                  The system shall        P1
                          support generating      
                          reader-friendly Wikis.  

  FR-030                  Wikis shall support     P1
                          customizable navigation 
                          and appearance.         

  FR-031                  The system shall        P1
                          support private,        
                          unlisted, and public    
                          publishing.             

  FR-032                  The system shall        P2
                          support                 
                          password-protected      
                          publications.           

  FR-033                  The system shall        P1
                          support document and    
                          section visibility      
                          controls.               

  FR-034                  The system shall        P2
                          support spoilers and    
                          hidden content.         

  FR-035                  The system shall        P1
                          support collaborative   
                          World membership.       

  FR-036                  The system shall        P1
                          provide role-based      
                          access control.         

  FR-037                  The system shall        P1
                          support real-time       
                          collaboration and       
                          presence.               

  FR-038                  The system shall        P1
                          support sharing         
                          individual documents.   

  FR-039                  The system shall        P2
                          support multiple World  
                          Eras.                   

  FR-040                  The system shall        P3
                          support multiple        
                          application Projects    
                          within a World.         

  FR-041                  The system shall        P2
                          support discovering and 
                          installing external     
                          tools.                  

  FR-042                  The system shall        P3
                          support a developer     
                          Workshop and SDK.       

  FR-043                  The system shall        P1
                          support a centralized   
                          Media Gallery.          

  FR-044                  The system shall        P0
                          provide automatic       
                          saving and              
                          synchronization.        

  FR-045                  The system shall        P1
                          provide document        
                          revision history.       

  FR-046                  The system shall        P1
                          support document        
                          archiving and           
                          restoration.            

  FR-047                  The system shall        P2
                          support World import    
                          and export.             

  FR-048                  The system shall        P2
                          support customizable    
                          workspace themes.       

  FR-049                  The system shall        P1
                          support multiple tabs   
                          and workspace           
                          navigation.             

  FR-050                  The system shall        P0
                          provide search across   
                          World content.          

  FR-051                  The system shall        P3
                          provide developer APIs  
                          and external            
                          integrations.           

  FR-052                  All product features    P0
                          shall be available      
                          without                 
                          subscription-based      
                          restrictions.           
  -----------------------------------------------------------------------

## 19. Non-Functional Requirements

These requirements describe how the system should operate rather than
which features it provides.

  -----------------------------------------------------------------------
  ID                                  Requirement
  ----------------------------------- -----------------------------------
  NFR-001                             The interface shall remain
                                      responsive while users create and
                                      edit content.

  NFR-002                             Changes shall be persisted without
                                      requiring manual saving.

  NFR-003                             Collaborative changes shall
                                      synchronize between connected
                                      users.

  NFR-004                             The system shall handle temporary
                                      network disconnections gracefully.

  NFR-005                             User content shall be protected
                                      through appropriate authorization.

  NFR-006                             Documents shall remain accessible
                                      according to World membership and
                                      permissions.

  NFR-007                             The platform shall support
                                      extensible document types and
                                      tools.

  NFR-008                             Content shall be reusable across
                                      different supported tools.

  NFR-009                             The platform shall support large
                                      and complex Worlds.

  NFR-010                             The interface shall accommodate
                                      different screen sizes and input
                                      methods.

  NFR-011                             AI assistance shall remain optional
                                      and controllable by users.

  NFR-012                             User content shall be handled
                                      according to a transparent privacy
                                      policy.

  NFR-013                             Published content shall respect its
                                      configured visibility and access
                                      permissions.

  NFR-014                             The platform shall provide recovery
                                      mechanisms for accidental content
                                      modifications and deletion.

  NFR-015                             All features shall be accessible
                                      without subscription-based
                                      entitlements.
  -----------------------------------------------------------------------

## 20. Overall Software Architecture

Based on the documented functionality, Rossete can be conceptually
divided into the following subsystems:

``` text
Presentation Layer
├── Workspace
├── Navigation
├── Tabs
├── Editors
└── Responsive UI

Application Layer
├── World Management
├── Card Management
├── Document System
├── Connection Engine
├── AI Assistance
├── Collaboration
├── Publishing
└── Tools Framework

Core Data Layer
├── Worlds
├── Eras
├── Projects
├── Documents
├── Cards
├── Properties
├── Relationships
└── Media

Infrastructure Layer
├── Persistence
├── Synchronization
├── Authentication
├── Authorization
├── Search
├── APIs
└── Storage
```

This is a conceptual decomposition for Rossete, not a prescribed
implementation technology or a claim about another product's exact
internal source-code architecture.

## 21. Important Architectural Distinctions

There are several details worth preserving when implementing Rossete:

1.  **Cards are not ordinary pages.** They are typed entities with
    reusable properties and relationships.
2.  **Documents and tools are separate concepts.** A tool creates or
    edits a document; a document can contain blocks provided by multiple
    tools.
3.  **Recognition is not the same as linking.** Detecting a new entity
    and linking an existing entity are two different operations.
4.  **Relationships have multiple representations.** Card properties,
    Relation Trees, and Graph connections should not automatically be
    assumed to be interchangeable.
5.  **Wiki is a publishing layer, not a second knowledge base.** It
    presents selected content from the World.
6.  **Quill is connected to the World.** Its value comes from contextual
    access to existing Cards and documents.
7.  **The AI writing assistant is context-aware.** It should use
    relevant World information while preserving the user's creative
    authority.
8.  **Tools are extensible.** The platform is not limited to its
    original collection of built-in functionality.
9.  **Worlds, Eras, and Projects have distinct meanings.** They should
    not be collapsed into a conventional folder hierarchy.
10. **Availability is universal.** The current product scope does not
    include subscription-based feature restrictions.

## 22. Final Product Definition

**Rossete is an extensible, collaborative worldbuilding and storytelling
environment built around a centralized, interconnected knowledge
system.**

It allows creators to construct structured worlds using customizable
Cards, define properties and relationships between entities, and
organize information through hierarchical sections and documents.

The platform provides specialized visualization and organization tools,
including interactive maps, historical timelines, relationship trees,
world graphs, infinite canvases, and structured tables.

Its recognition system identifies potential entities in written content
and links existing entities through contextual mentions. Optional AI
assistance helps users structure information without replacing their
creative input. A contextual AI writing assistant can retrieve and
reason over relevant World information, help maintain consistency, and
assist with narrative development.

Beyond worldbuilding, Rossete provides Quill for narrative writing, Wiki
for publishing, collaboration features for shared creation, and an
extensible Workshop for third-party tools and integrations.

The result is a unified environment where structured information, visual
relationships, narrative content, AI assistance, and collaborative
workflows operate on the same underlying universe.

## 23. Product Philosophy

The central idea behind Rossete is:

> **One shared universe of information, multiple ways to understand,
> organize, connect, and communicate it.**

Rossete serves three primary creative perspectives:

  -----------------------------------------------------------------------
  Audience                            Primary needs
  ----------------------------------- -----------------------------------
  Game Directors                      Systems, entities, relationships,
                                      production planning, and reference
                                      material.

  Story Writers                       Narratives, characters, lore,
                                      chapters, and continuity.

  Historians and World Researchers    Chronology, sources, people,
                                      places, events, and interconnected
                                      knowledge.
  -----------------------------------------------------------------------

Cards and Relations should form the foundation of Rossete. Every other
subsystem should build on them. This creates a coherent architecture
rather than a collection of unrelated productivity tools.
