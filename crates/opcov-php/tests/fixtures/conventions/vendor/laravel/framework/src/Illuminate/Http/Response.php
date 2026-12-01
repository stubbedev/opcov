<?php

namespace Illuminate\Http;

class Response
{
    /**
     * @param  mixed  $content
     * @param  int  $status
     * @param  array  $headers
     */
    public function __construct($content = '', $status = 200, array $headers = [])
    {
        $this->setContent($content);
    }

    public function setContent(mixed $content): static
    {
        return $this;
    }
}
