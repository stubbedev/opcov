<?php

namespace Illuminate\Mail\Mailables;

class Content
{
    public function __construct(
        ?string $view = null,
        ?string $html = null,
        ?string $text = null,
        ?string $markdown = null,
        array $with = [],
        ?string $htmlString = null,
    ) {
    }
}
