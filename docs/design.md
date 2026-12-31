> **Replaced on 2026-12-24.** This was the brief for the first homepage. The site now follows the design below, on every page; the rest of this file is kept for history. GSAP, ScrollTrigger and Lenis are no longer used.
>
> - **Idea:** the serial slip you get at the counter. A booking is a slip: the time on a stub, a dashed tear line, notches.
> - **Colours** (`web/styles/input.css`): a light neutral page (`paper`), white surfaces with a fine border, evergreen (`brand`) for actions, marigold (`sun`) only for "your slip", new things, the current step and the owner's + button. Red only for cancelling.
> - **Type:** Anek Latin + Anek Bangla, one family for both languages. Never below 14px.
> - **Surfaces:** radius 0.75rem for cards, 0.625rem for buttons and fields. Two depths: `shadow-card` (lying on the page) and `shadow-lift` (above it). Use the tokens, never a new shadow or radius.
> - **Frame** (`frames.css`): a white bar on top, the owner's menu at the side in groups (at the thumb on a phone). Pages are at most 72rem wide.
> - **Every page starts with `head`:** title, one line of text, and the page's main action at the right. Then `split`: the work on the left, what helps with it on the right (one column on a phone). Settings (`profile.templ`) start with `cover`, a green top with the picture over its edge, then tabs: `tabset` and one `pane` each. The tabs are radio buttons, so what was typed stays and no script is needed; a tab with a problem opens and has a red dot. Forms end with `foot`. A list with nothing in it uses `empty`, and says what to do.
> - **Lists** are one white sheet with lines (`sheet`, `agenda`), not a pile of boxes. The week is a list on a phone and seven columns on a computer.
> - **Setup** (`setup`, `rail`): the five steps by name at the side, one form, and `preview`: the customer's page, filled in while the owner types (`data-show` in `owner.js`).
> - **One main button per view.** Others are white. Rare things are under "More" or closed until tapped.
> - **Types of business** (`TypeChoice`, `types.css`): white cards with a line icon and the name, and buttons above to see one group. Green icons, violet for classes, yellow for events. The same on the homepage and at setup.
> - **Homepage sections** (`.scene` in `landing.css`): waves in the corners and dots, in the shades of the section's background. Sections that touch use different corners. Dots never sit behind text. In the app, waves are only on dark green areas: log in, setup steps, the top of a business's page.
> - **Motion:** the slip prints once, when a booking is made. Nothing else moves, and nothing moves for people who turned motion off.
> - **Words:** short, everyday, in both languages (`internal/i18n/bn.go`).
> - **Check** every change at 360, 390, 430, 768, 1024, 1280, 1366, 1440 and 1920px, in both languages, with errors, with nothing in the list, and with a full day.
> - **Tried and dropped:** cartoon drawings, stock photos and picture cards for the business types.

# Premium SaaS Website — Design & Motion Engineering Brief

## Role

Act as a world-class Creative Frontend Developer, Senior UI/UX Designer, and Motion Design Engineer.

Your task is to design and implement a visually stunning, premium-quality SaaS website inspired by the visual sophistication, smooth motion design, and interactive storytelling of websites like:

- https://www.reviews.io/
- https://linear.app/
- https://www.apple.com/
- https://www.raycast.com/

Do not copy their exact layouts, branding, or assets. Use them as inspiration for visual quality, animation smoothness, interaction patterns, and design sophistication.

The result should look like a professionally designed product website created by an experienced design and engineering team.

---

## 1. Primary Design Philosophy

The website must feel:

- Premium
- Modern
- Minimal
- Professional
- Interactive
- Smooth
- Lightweight
- Visually engaging
- Technically sophisticated

Avoid generic AI-generated website designs.

Do not create a static landing page with a few buttons and ordinary cards.

Every section should have a clear visual purpose and carefully designed interactions.

The website should communicate quality through its motion, typography, spacing, composition, and attention to detail.

**The primary objective is to achieve exceptional motion design and smoothness without sacrificing performance or usability.**

---

## 2. Visual Design System

### Color palette

Create a consistent, professional color system.

- Use a sophisticated primary brand color.
- Use subtle gradients for backgrounds and visual accents.
- Use neutral backgrounds with carefully selected contrast.
- Use soft shadows instead of excessive borders.
- Use translucent surfaces only where appropriate.
- Use subtle accent colors to highlight important elements.

Avoid:

- Excessive gradients.
- Random colorful backgrounds.
- Too many competing accent colors.
- Excessive glassmorphism.
- Unnecessary decorative elements.

### Typography

Use modern typography with excellent readability.

Suggested fonts:

- Inter
- Geist
- Manrope
- Plus Jakarta Sans

Typography should have:

- Strong visual hierarchy.
- Large, expressive hero headings.
- Carefully controlled line heights.
- Balanced letter spacing.
- Consistent font weights.

### Layout

Use:

- Generous whitespace.
- Consistent spacing.
- Balanced content widths.
- Responsive grid systems.
- Asymmetric layouts where appropriate.
- Clear visual hierarchy.

The design must look excellent on desktop, tablet, and mobile.

---

## 3. Hero Section — Most Important

The hero section must immediately communicate the product's value and establish the visual identity.

Include:

- A compelling headline.
- A concise supporting description.
- Primary and secondary CTA buttons.
- An animated product visualization.
- Floating UI elements around the main product visualization.
- Subtle background motion.
- Carefully coordinated entrance animations.

### Hero animation requirements

Implement a sophisticated animation sequence:

1. Background elements appear gradually.
2. The main heading enters with a smooth reveal.
3. Supporting text fades and moves into position.
4. CTA buttons appear with a slight stagger.
5. The main product visualization enters with a subtle scale and opacity transition.
6. Floating UI cards appear independently.
7. Decorative elements move continuously with subtle floating motion.

Use natural easing curves and carefully controlled animation durations.

The animation should feel elegant, not exaggerated.

Do not animate everything simultaneously.

---

## 4. Advanced Motion Design

This is the most important technical requirement.

Use a combination of CSS animations, GSAP, and ScrollTrigger where appropriate.

### A. Scroll-triggered animations

Create animations that respond naturally to scrolling.

Examples:

- Sections gradually reveal as they enter the viewport.
- Text moves upward with subtle opacity transitions.
- Product illustrations transform as the user scrolls.
- Images reveal through clipping or masking.
- Cards appear with staggered timing.
- Background elements move at different speeds.

Use scroll-based animation selectively.

Do not force every section to have a scroll animation.

### B. Floating animations

Implement natural floating motion for:

- Product cards.
- Dashboard elements.
- Notification cards.
- Icons.
- Decorative shapes.
- Illustrations.

Use different animation durations and subtle movement distances to avoid mechanical repetition.

### C. Parallax effects

Create depth using multiple visual layers.

- Background moves slowly.
- Foreground elements move slightly faster.
- Floating objects have independent movement.
- Product illustrations respond to scrolling.

Keep the effect subtle and avoid excessive movement.

### D. Staggered animations

Use staggered animations for:

- Feature cards.
- Testimonials.
- Product screenshots.
- Navigation items.
- Logos.
- Statistics.

Each element should enter naturally rather than appearing simultaneously.

### E. Micro-interactions

Add polished interactions to:

- Buttons.
- Navigation links.
- Cards.
- Tabs.
- Dropdowns.
- Icons.
- Interactive product elements.

Examples:

- Buttons have subtle hover movement.
- Cards slightly elevate on hover.
- Icons respond naturally to interaction.
- Navigation transitions smoothly.
- Interactive elements provide clear feedback.

---

## 5. Smooth Scrolling Experience

Use Lenis for smooth scrolling if compatible with the existing project.

Requirements:

- Natural scrolling behavior.
- No noticeable lag.
- No scroll locking.
- Proper integration with GSAP ScrollTrigger.
- Support for touch devices.
- Correct behavior when navigating to anchor links.
- No interference with browser accessibility or reduced-motion settings.

Smooth scrolling must feel natural, not artificially slow.

---

## 6. Homepage Section Structure

Build the homepage with the following sections, adapting the content to the actual product.

### Section 1: Navigation

- Clean, minimal navigation.
- Logo on the left.
- Navigation links.
- Primary CTA on the right.
- Sticky or intelligently transitioning header.
- Smooth mobile navigation menu.

### Section 2: Hero

- Large headline.
- Supporting description.
- CTA buttons.
- Animated product visualization.
- Floating UI elements.
- Subtle animated background.

### Section 3: Social Proof

- Customer or partner logos.
- Animated horizontal logo marquee.
- Statistics and metrics.
- Smooth entrance animations.

### Section 4: Problem and Solution

- Explain the problem the product solves.
- Present the solution visually.
- Use alternating text and visual layouts.
- Add scroll-triggered transitions.

### Section 5: Product Showcase

- Present the most important product features.
- Use animated interface mockups.
- Demonstrate actual product workflows.
- Use sticky visual storytelling if appropriate.
- Transition between different product states.

### Section 6: Features

- Modern feature grid.
- Interactive cards.
- Custom illustrations or UI visualizations.
- Subtle hover interactions.
- Staggered entrance animations.

### Section 7: How It Works

- Present the product workflow in simple steps.
- Use animated connectors or progress indicators.
- Reveal each step as the user scrolls.

### Section 8: Testimonials

- Elegant testimonial cards.
- Customer profile elements.
- Smooth carousel or horizontal scrolling where appropriate.

### Section 9: Pricing (if applicable)

- Clean pricing cards.
- Clear feature comparison.
- Interactive billing toggle if needed.
- Subtle hover states.

### Section 10: Final CTA

- Strong closing headline.
- Supporting text.
- Prominent CTA.
- Beautiful background treatment.

### Section 11: Footer

- Organized navigation.
- Product links.
- Company information.
- Social links.
- Legal information.

---

## 7. Animation Engineering Requirements

Use the following technologies where they make sense:

- GSAP for complex timelines and advanced motion.
- GSAP ScrollTrigger for scroll-based animations.
- Lenis for smooth scrolling.
- CSS transitions and keyframes for lightweight effects.
- Motion for React component-level interactions, if appropriate.
- Lottie or Rive for specialized illustrations when needed.

Avoid using multiple animation libraries to achieve the same effect unnecessarily.

### Animation quality standards

Every animation must have:

- Purpose.
- Consistent timing.
- Appropriate easing.
- Natural movement.
- Smooth transitions.
- No sudden jumps.
- No flickering.
- No unintended layout shifts.

Prefer animating:

- transform
- opacity
- clip-path (selectively)

Avoid continuously animating expensive layout properties such as:

- width
- height
- top
- left
- margin

Use GPU-friendly animation techniques where appropriate.

---

## 8. Performance Requirements

Visual quality must not compromise performance.

Requirements:

- Aim for consistent 60 FPS.
- Avoid unnecessary React re-renders.
- Avoid excessive DOM elements.
- Optimize images and videos.
- Lazy-load below-the-fold media.
- Use efficient animation timelines.
- Clean up event listeners and animation instances.
- Prevent memory leaks.
- Avoid expensive blur and filter effects on large areas.
- Ensure animations work well on lower-powered devices.

Respect `prefers-reduced-motion`.

Provide simplified animation behavior for mobile devices when necessary.

---

## 9. Responsive Design

Desktop:

- Rich visual composition.
- Multi-layer animations.
- Large typography.
- Detailed product visualizations.

Tablet:

- Balanced spacing.
- Reduced animation complexity.
- Responsive grid layouts.

Mobile:

- Simplified animations.
- Optimized product visualizations.
- Touch-friendly controls.
- No horizontal overflow.
- No unnecessary parallax.
- Fast loading.

Do not simply shrink the desktop layout.

Design each breakpoint intentionally.

---

## 10. Implementation Rules

Before writing code:

1. Inspect the existing project.
2. Identify the framework and current architecture.
3. Understand the existing components and styling system.
4. Reuse existing dependencies where possible.
5. Do not unnecessarily rewrite working application logic.
6. Identify the appropriate places for animation components.

During implementation:

- Use reusable components.
- Keep animation logic organized.
- Separate visual presentation from business logic.
- Use semantic HTML.
- Maintain accessibility.
- Keep the code maintainable.
- Avoid unnecessary dependencies.
- Do not use placeholder content where actual product information is available.

Do not build the entire website as one enormous component.

---

## 11. Final Quality Checklist

Before considering the implementation complete, verify:

- [ ]  The hero section looks visually impressive.
- [ ]  Animations feel smooth and natural.
- [ ]  No elements jump unexpectedly.
- [ ]  Scroll-triggered animations work correctly.
- [ ]  Floating elements have natural movement.
- [ ]  Hover interactions feel polished.
- [ ]  Navigation works properly.
- [ ]  Responsive layouts work on mobile.
- [ ]  No horizontal overflow.
- [ ]  No console errors.
- [ ]  No unnecessary animation loops.
- [ ]  Reduced-motion preferences are respected.
- [ ]  Page loading performance remains good.
- [ ]  All buttons and links work.
- [ ]  Existing application functionality remains intact.

---

## 12. Most Important Instruction

Do not prioritize adding more animations.

Prioritize making fewer animations exceptionally smooth.

I want the website to have the same level of visual sophistication and motion quality associated with premium SaaS websites and award-winning web experiences.

The final result should feel intentionally designed, professionally engineered, and delightful to interact with.

**Think like a creative agency building a premium SaaS website, not an AI generating a generic landing page.**
