<?php

namespace Illuminate\Mail;

class Mailable
{
    /**
     * @param  string  $view
     * @param  array  $data
     * @return $this
     */
    public function view($view, array $data = [])
    {
        return $this;
    }
}
