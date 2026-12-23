<?php

namespace Illuminate\View;

class AnonymousComponent extends Component
{
    public function __construct(protected $view, protected $data)
    {
    }

    public function render()
    {
        return $this->view;
    }
}
