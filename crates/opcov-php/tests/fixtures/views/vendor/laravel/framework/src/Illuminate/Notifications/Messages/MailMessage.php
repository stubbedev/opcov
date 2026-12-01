<?php

namespace Illuminate\Notifications\Messages;

class MailMessage
{
    /**
     * @param  string  $view
     * @param  array  $data
     * @return $this
     */
    public function markdown($view, array $data = [])
    {
        return $this;
    }
}
